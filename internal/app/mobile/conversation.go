package mobile

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	_ "github.com/dyike/keel/ui/highlight"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type toolResultEntry struct {
	key    string
	text   string
	at     time.Time
	failed bool
}

type stepChecklistItem struct {
	Title  string
	Status string // "done", "in_progress", "pending", "skipped", "failed"
}

type message struct {
	key, label, body, permission string
	kind                         agentrun.EventKind
	streamID                     string
	at                           time.Time
	failed                       bool
	settled                      bool
	activeProcess                bool
	queueID                      string
	canSteer                     bool
	permTitle, permDesc, permCmd string
	question                     *questionDraft
	permNote                     string
	assistant                    bool
	doc                          *markdown.Doc
	details                      []toolResultEntry
	tools                        []message
	steps                        []stepChecklistItem
	attachments                  []string
}

func formatPermissionInput(input map[string]any) string {
	if len(input) == 0 {
		return ""
	}
	if len(input) == 1 {
		if cmd, ok := input["command"].(string); ok && strings.TrimSpace(cmd) != "" {
			return "$ " + cleanDisplayText(cmd)
		}
	}
	data, err := json.MarshalIndent(input, "", "  ")
	if err != nil {
		return ""
	}
	return cleanDisplayText(string(data))
}

func normalizeStepStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "done", "completed", "complete", "finished", "passed", "succeeded", "success":
		return "done"
	case "in_progress", "in-progress", "inprogress", "running", "active":
		return "in_progress"
	case "failed", "error":
		return "failed"
	case "skipped", "cancelled", "canceled":
		return "skipped"
	default:
		return "pending"
	}
}

func parseStepChecklistEvent(kind agentrun.EventKind, raw string) ([]stepChecklistItem, bool) {
	body := strings.TrimSpace(raw)
	if body == "" {
		return nil, false
	}
	switch kind {
	case agentrun.KindToolUse:
		return parseToolStepChecklist(body)
	case agentrun.KindReasoning:
		return parseMarkdownStepChecklist(body)
	default:
		return nil, false
	}
}

func parseToolStepChecklist(body string) ([]stepChecklistItem, bool) {
	name := ""
	rawJSON := body
	if start := strings.IndexByte(body, '{'); start > 0 {
		name = strings.ToLower(strings.TrimSpace(body[:start]))
		rawJSON = body[start:]
	} else if !strings.HasPrefix(body, "{") {
		return nil, false
	}
	var args map[string]any
	if json.Unmarshal([]byte(rawJSON), &args) != nil {
		return nil, false
	}
	desc := ""
	if v, ok := args["description"].(string); ok {
		desc = strings.ToLower(strings.TrimSpace(v))
	}
	isKnown := func(s string) bool {
		return strings.Contains(s, "update_steps") ||
			strings.Contains(s, "update_plan") ||
			strings.Contains(s, "todowrite") ||
			strings.Contains(s, "todo_write")
	}
	extract := func(key string) ([]stepChecklistItem, bool) {
		rawList, ok := args[key].([]any)
		if !ok || len(rawList) == 0 {
			return nil, false
		}
		items := make([]stepChecklistItem, 0, len(rawList))
		for _, rawItem := range rawList {
			obj, ok := rawItem.(map[string]any)
			if !ok {
				return nil, false
			}
			title := ""
			for _, field := range []string{"title", "content", "step", "label", "text"} {
				if v, ok := obj[field].(string); ok && strings.TrimSpace(v) != "" {
					title = cleanDisplayText(strings.TrimSpace(v))
					break
				}
			}
			if title == "" {
				return nil, false
			}
			statusRaw, _ := obj["status"].(string)
			items = append(items, stepChecklistItem{
				Title:  title,
				Status: normalizeStepStatus(statusRaw),
			})
		}
		return items, len(items) > 0
	}
	if isKnown(name) || isKnown(desc) {
		for _, key := range []string{"steps", "todos", "plan", "entries"} {
			if items, ok := extract(key); ok {
				return items, true
			}
		}
		return nil, false
	}
	for _, key := range []string{"steps", "todos"} {
		if rawList, ok := args[key].([]any); ok && len(rawList) > 0 {
			allHaveStatus := true
			for _, rawItem := range rawList {
				obj, ok := rawItem.(map[string]any)
				if !ok {
					allHaveStatus = false
					break
				}
				if _, ok := obj["status"].(string); !ok {
					allHaveStatus = false
					break
				}
			}
			if allHaveStatus {
				if items, ok := extract(key); ok {
					return items, true
				}
			}
		}
	}
	return nil, false
}

func parseMarkdownStepChecklist(body string) ([]stepChecklistItem, bool) {
	lines := strings.Split(body, "\n")
	items := make([]stepChecklistItem, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		var status, rest string
		switch {
		case strings.HasPrefix(line, "- [x] "), strings.HasPrefix(line, "- [X] "):
			status, rest = "done", strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [~] "):
			status, rest = "in_progress", strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [ ] "):
			status, rest = "pending", strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [!] "):
			status, rest = "failed", strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [-] "):
			status, rest = "skipped", strings.TrimSpace(line[6:])
		default:
			return nil, false
		}
		if rest == "" {
			return nil, false
		}
		items = append(items, stepChecklistItem{Title: cleanDisplayText(rest), Status: status})
	}
	return items, len(items) > 0
}

func stepChecklistProgress(items []stepChecklistItem) (done, total int, current string, failed int) {
	total = len(items)
	for _, item := range items {
		switch item.Status {
		case "done":
			done++
		case "in_progress":
			if current == "" {
				current = item.Title
			}
		case "failed":
			failed++
		}
	}
	return done, total, current, failed
}

func formatFileChangeBody(e agentrun.Event) string {
	if len(e.FileChanges) > 0 {
		var lines []string
		for _, fc := range e.FileChanges {
			if p := strings.TrimSpace(fc.Path); p != "" {
				lines = append(lines, p)
			}
		}
		if len(lines) > 0 {
			return strings.Join(lines, "\n")
		}
	}
	return e.Text
}

func isProcessGroup(m message) bool {
	return len(m.tools) > 0 || len(m.steps) > 0
}

func transcript(r mobile.RunView) []message {
	var out []message
	if r.EventsOffset > 0 {
		out = append(out, message{key: "earlier"})
	} else if r.Prompt != "" || len(r.Attachments) > 0 {
		var paths []string
		for _, att := range r.Attachments {
			if p := strings.TrimSpace(att.StoredPath); p != "" {
				paths = append(paths, p)
			}
		}
		out = append(out, message{key: "prompt", label: "我", body: r.Prompt, attachments: paths})
	}
	// Track the latest resolution index per ID so a reused request ID in a
	// later turn (for example ACP's per-process "agy-1") is not hidden by an
	// earlier turn's resolution.
	answeredAt := map[string]int{}
	resolvedAt := map[string]int{}
	for i, e := range r.Events {
		if e.Kind == agentrun.KindUserInputResolved && e.UserInput != nil {
			answeredAt[e.UserInput.ID] = i
		}
		if e.Kind == agentrun.KindPermissionResolved && e.Permission != nil {
			resolvedAt[e.Permission.ID] = i
		}
	}

	// Track tool calls inside the active process group so ToolResult events
	// pair directly onto their ToolUse call, matching desktop conversation.go.
	type toolRef struct {
		groupIdx int
		toolIdx  int
	}
	callsByStream := map[string]toolRef{}
	var legacyQueue []toolRef
	stepCallStream := map[string]bool{}
	pendingLegacyStepResult := false
	stepOwnerByScope := map[string]int{}
	turnSeq := 0

	ensureGroup := func(key string, at time.Time) int {
		if len(out) == 0 || !isProcessGroup(out[len(out)-1]) {
			out = append(out, message{key: "tools-" + key, at: at})
		}
		return len(out) - 1
	}

	stepScope := func(streamID string) string {
		if stepID, _, ok := strings.Cut(streamID, ":"); ok && stepID != "" {
			return "step:" + stepID
		}
		return fmt.Sprintf("turn:%d", turnSeq)
	}

	agent := cmp.Or(string(r.Runtime), "Agent")
	last := ""
	for i, e := range r.Events {
		m := message{
			key:         strconv.Itoa(i + r.EventsOffset),
			kind:        e.Kind,
			body:        e.Text,
			streamID:    e.StreamID,
			at:          e.At,
			failed:      e.Failed,
			attachments: e.Attachments,
		}
		switch e.Kind {
		case "user_message":
			m.label = "我"
			legacyQueue = nil
			pendingLegacyStepResult = false
			turnSeq++
		case agentrun.KindMessage:
			m.label = agent
			m.assistant = true
			last = e.Text
			legacyQueue = nil
		case agentrun.KindReasoning:
			m.label = "思考过程"
		case agentrun.KindToolUse:
			m.label = "调用工具"
		case agentrun.KindToolResult:
			m.label = "工具输出"
		case agentrun.KindFileChange:
			m.label = "文件变更"
			m.body = formatFileChangeBody(e)
		case agentrun.KindError:
			m.label = "错误"
		case agentrun.KindUserInputResolved:
			// The request may be outside the current history page. Render only
			// confirmed answers from the resolution, in question order.
			response := e.UserInputResponse
			if e.UserInput == nil || response == nil || response.Cancelled || response.Closed {
				continue
			}
			var pairs []string
			for _, q := range e.UserInput.Questions {
				if answer := strings.TrimSpace(response.Answers[q.ID]); !q.IsSecret && answer != "" {
					pairs = append(pairs, q.Question+"\n\n"+answer)
				}
			}
			if len(pairs) == 0 {
				continue
			}
			m.label, m.body = "我", strings.Join(pairs, "\n\n")
		case agentrun.KindUserInputRequest:
			if r.Status != "running" {
				continue
			}
			if e.UserInput != nil {
				if at, ok := answeredAt[e.UserInput.ID]; ok && at > i {
					continue
				}
			}
			m.label = "交互请求"
			m.question = newQuestionDraft(r.ID, e.UserInput)
			if m.question == nil {
				m.body = "请在电脑端查看并回答问题。"
			} else {
				m.body = e.UserInput.Questions[0].Question
			}
			legacyQueue = nil
		case agentrun.KindPermissionRequest:
			p := e.Permission
			if p == nil || r.Status != "running" {
				continue
			}
			if at, ok := resolvedAt[p.ID]; ok && at > i {
				continue
			}
			m.label = "请求授权"
			m.permTitle = cleanDisplayText(cmp.Or(p.Title, p.DisplayName, p.ToolName, e.Text))
			m.permDesc = cleanDisplayText(p.Description)
			m.permCmd = formatPermissionInput(p.Input)
			m.body = m.permTitle
			if m.permDesc != "" {
				m.body += "\n" + m.permDesc
			}
			if m.permCmd != "" {
				m.body += "\n" + m.permCmd
			}
			if p.RequiresUserInteraction || p.ID == "" {
				m.permNote = "请在电脑端处理此授权请求。"
				m.body += "\n" + m.permNote
			} else {
				m.permission = p.ID
			}
			legacyQueue = nil
		default:
			continue
		}

		if strings.TrimSpace(m.body) == "" && len(m.attachments) == 0 {
			continue
		}

		// Checklist events (update_steps / TodoWrite / ACP checklist reasoning)
		// update the turn's single authoritative step checklist instead of showing raw JSON.
		if steps, ok := parseStepChecklistEvent(e.Kind, m.body); ok {
			gIdx := ensureGroup(m.key, m.at)
			scope := stepScope(e.StreamID)
			if prev, exists := stepOwnerByScope[scope]; exists && prev != gIdx && prev < len(out) {
				out[prev].steps = nil
			}
			out[gIdx].steps = steps
			stepOwnerByScope[scope] = gIdx
			if e.Kind == agentrun.KindToolUse {
				if e.StreamID != "" {
					stepCallStream[e.StreamID] = true
				} else {
					pendingLegacyStepResult = true
				}
			}
			continue
		}
		if e.Kind == agentrun.KindToolResult {
			if e.StreamID != "" && stepCallStream[e.StreamID] {
				continue
			}
			if e.StreamID == "" && pendingLegacyStepResult {
				pendingLegacyStepResult = false
				continue
			}
		}

		// Pair ToolResult onto its matching ToolUse when available.
		if e.Kind == agentrun.KindToolResult {
			var ref toolRef
			var found bool
			if e.StreamID != "" {
				ref, found = callsByStream[e.StreamID]
			} else if len(legacyQueue) > 0 {
				ref = legacyQueue[0]
				legacyQueue = legacyQueue[1:]
				found = true
			}
			if found && ref.groupIdx < len(out) && ref.toolIdx < len(out[ref.groupIdx].tools) {
				target := &out[ref.groupIdx].tools[ref.toolIdx]
				target.details = append(target.details, toolResultEntry{
					key:    m.key,
					text:   m.body,
					at:     m.at,
					failed: m.failed,
				})
				target.settled = true
				target.failed = target.failed || m.failed
				continue
			}
		}

		switch {
		case e.Kind == agentrun.KindToolUse || e.Kind == agentrun.KindToolResult || e.Kind == agentrun.KindFileChange || e.Kind == agentrun.KindReasoning:
			gIdx := ensureGroup(m.key, m.at)
			tIdx := len(out[gIdx].tools)
			out[gIdx].tools = append(out[gIdx].tools, m)
			if e.Kind == agentrun.KindToolUse {
				ref := toolRef{groupIdx: gIdx, toolIdx: tIdx}
				if e.StreamID != "" {
					callsByStream[e.StreamID] = ref
				} else {
					legacyQueue = append(legacyQueue, ref)
				}
			}
		default:
			out = append(out, m)
		}
	}
	// A previous step's summary must not close the live group. Mark it
	// before appending queued follow-ups, which belong to a later turn.
	if r.Status == "running" && r.Error == "" && len(out) > 0 && isProcessGroup(out[len(out)-1]) {
		out[len(out)-1].activeProcess = true
	} else if r.Result != nil && r.Result.FinalMessage != "" && last != r.Result.FinalMessage {
		out = append(out, message{key: "result", label: agent, assistant: true, body: r.Result.FinalMessage})
	}
	if r.Error != "" {
		out = append(out, message{key: "error", label: "错误", body: r.Error})
	}
	for _, q := range r.Queued {
		out = append(out, message{key: "queue-" + q.ID, queueID: q.ID, canSteer: q.CanSteer && r.Status == "running", label: "待发送", body: q.Text, attachments: q.Attachments})
	}
	// Strip any process group stubs whose steps were moved to a later group in the same turn.
	cleaned := out[:0]
	for _, m := range out {
		if strings.HasPrefix(m.key, "tools-") && !isProcessGroup(m) {
			continue
		}
		cleaned = append(cleaned, m)
	}
	return cleaned
}

func messageSignature(m message) string {
	var b strings.Builder
	if m.activeProcess {
		b.WriteString("active|")
	}
	if m.canSteer {
		b.WriteString("steer|")
	}
	b.WriteString(m.label)
	b.WriteByte('|')
	b.WriteString(m.body)
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(len(m.tools)))
	for _, t := range m.tools {
		b.WriteByte(',')
		b.WriteString(t.key)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(len(t.details)))
		if t.settled {
			b.WriteByte('s')
		}
		if t.failed {
			b.WriteByte('f')
		}
	}
	b.WriteByte('|')
	for _, s := range m.steps {
		b.WriteString(s.Status)
		b.WriteByte(':')
		b.WriteString(s.Title)
		b.WriteByte(';')
	}
	return b.String()
}

func (a *client) setMessages() {
	// Reuse documents across snapshots, including when prepending older history.
	docs := map[string]*markdown.Doc{}
	var previousActive string
	drafts := map[string]*questionDraft{}
	prevSigs := make(map[string]string, len(a.messages))
	for _, m := range a.messages {
		if m.activeProcess {
			previousActive = m.key
		}
		if d := m.question; d != nil && d.runID == a.run.ID {
			drafts[d.request.ID] = d
		}
		prevSigs[m.key] = messageSignature(m)
		if m.doc != nil {
			docs[m.key] = m.doc
		}
		for _, t := range m.tools {
			if t.doc != nil {
				docs[t.key] = t.doc
			}
		}
	}
	a.messages = nil
	var keys []string
	var changed []string
	for _, m := range transcript(a.run) {
		if d := m.question; d != nil {
			if old := drafts[d.request.ID]; old != nil {
				m.question = old
			}
		}
		if m.activeProcess && m.key == previousActive {
			previousActive = ""
		}
		if d := docs[m.key]; m.assistant && d != nil {
			if d.Source() != m.body {
				if rest, ok := strings.CutPrefix(m.body, d.Source()); ok {
					d.Append(rest)
				} else {
					d.SetSource(m.body)
				}
			}
			m.doc = d
		}
		for i := range m.tools {
			if d := docs[m.tools[i].key]; m.tools[i].assistant && d != nil {
				if d.Source() != m.tools[i].body {
					d.SetSource(m.tools[i].body)
				}
				m.tools[i].doc = d
			}
		}
		if prev, existed := prevSigs[m.key]; existed && prev != messageSignature(m) {
			changed = append(changed, m.key)
		}
		a.messages = append(a.messages, m)
		keys = append(keys, m.key)
	}
	// Clear only the override made while working, even for offscreen rows.
	if previousActive != "" {
		delete(a.expanded, previousActive)
	}
	a.scroll.SetKeys(keys)
	if len(changed) > 0 {
		a.scroll.Invalidate(changed...)
	}
}

// A model-provided image path belongs to the desktop. Never resolve it
// against phone files or fetch external URLs with the default loader.
func (a *client) document(text string) *markdown.Doc {
	service, id := a.service, a.run.ID
	return markdown.New(text).CodeBlockWrap(true).ImageLoader(func(ctx context.Context, path string) (image.Image, error) {
		data, _, err := service.ReadConversationImage(ctx, id, path)
		if err != nil {
			return nil, err
		}
		return core.DecodeImageBytes(data)
	})
}

func firstLineText(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(cleanDisplayText(s)), "\n")
	return strings.TrimSpace(line)
}

// shortenPathForMobile keeps the trailing 2-3 path segments readable on narrow
// phone widths instead of letting long workspace prefixes hide the filename.
func shortenPathForMobile(raw string) string {
	p := strings.TrimSpace(raw)
	if len(p) <= 36 || (!strings.Contains(p, "/") && !strings.Contains(p, "\\")) {
		return p
	}
	norm := strings.ReplaceAll(p, "\\", "/")
	parts := strings.Split(strings.Trim(norm, "/"), "/")
	if len(parts) <= 3 {
		return p
	}
	return "…/" + strings.Join(parts[len(parts)-3:], "/")
}

type toolCodeSection struct {
	label    string
	language string
	text     string
}

// mobileToolDisplay mirrors desktop OneCatch's toolDisplay: parses
// "ToolName {json}" or plain JSON/command payloads into clean Chinese action
// titles, Lucide icons, and structured code sections.
func mobileToolDisplay(t message) (title, body, icon string) {
	body = strings.TrimSpace(cleanDisplayText(t.body))
	icon = "wrench"
	if t.kind == agentrun.KindToolResult {
		return "工具结果", body, "terminal"
	}
	if t.kind == agentrun.KindFileChange {
		return "修改文件 · " + shortenPathForMobile(firstLineText(body)), body, "file-diff"
	}
	name, target, description := "", "", ""
	isPathTarget := false
	var args map[string]any
	if start := strings.Index(body, " {"); start > 0 && json.Unmarshal([]byte(body[start+1:]), &args) == nil {
		name = strings.TrimSpace(body[:start])
	} else if strings.HasPrefix(body, "{") && json.Unmarshal([]byte(body), &args) == nil {
		name = ""
	}
	if len(args) > 0 {
		description, _ = args["description"].(string)
		if description == "" {
			description, _ = args["toolSummary"].(string)
		}
		for _, key := range []string{"command", "cmd", "CommandLine", "file_path", "filePath", "path", "Path", "query", "url", "prompt"} {
			if value, ok := args[key].(string); ok && strings.TrimSpace(value) != "" {
				target = cleanDisplayText(value)
				isPathTarget = key == "file_path" || key == "filePath" || key == "path" || key == "Path"
				break
			}
		}
		if data, err := json.MarshalIndent(args, "", "  "); err == nil {
			body = string(data)
		}
	}
	lower := strings.ToLower(name)
	if name == "" {
		lower = strings.ToLower(strings.TrimSpace(t.body))
	}
	action := "调用工具"
	switch {
	case lower == "read" || lower == "read_file" || strings.HasSuffix(lower, "/read") || strings.HasSuffix(lower, ".read"):
		action, icon = "读取文件", "book-open"
	case lower == "write" || lower == "edit" || lower == "edit_file" || lower == "write_file" || strings.HasSuffix(lower, "/edit") || strings.HasSuffix(lower, ".edit"):
		action, icon = "修改文件", "file-diff"
	case lower == "grep" || lower == "glob" || lower == "search" || strings.Contains(lower, "search"):
		action, icon = "搜索", "search"
	case lower == "fetch" || strings.Contains(lower, "web"):
		action, icon = "获取内容", "globe"
	case lower == "bash" || lower == "shell" || lower == "exec_command" || lower == "run_command" || name == "":
		action, icon = "执行命令", "square-terminal"
	}
	if name == "" && (lower == "read" || lower == "write" || lower == "edit" || lower == "grep" || lower == "glob" || lower == "bash") {
		return action + " · 参数未保存", body, icon
	}
	switch {
	case strings.TrimSpace(description) != "":
		title = action + " · " + firstLineText(description)
	case target != "":
		shown := firstLineText(target)
		if isPathTarget {
			shown = shortenPathForMobile(shown)
		}
		title = action + " · " + shown
	case name != "":
		title = action + " · " + name
	default:
		title = action + " · " + firstLineText(body)
	}
	return title, body, icon
}

func mobileToolCodeSections(t message, label, body string) []toolCodeSection {
	language := "text"
	var args map[string]any
	if json.Unmarshal([]byte(body), &args) == nil && len(args) > 0 {
		language = "json"
		if label == "命令" {
			for _, key := range []string{"command", "cmd", "CommandLine"} {
				if command, ok := args[key].(string); ok && strings.TrimSpace(command) != "" {
					sections := []toolCodeSection{{label: "命令", language: "bash", text: cleanDisplayText(command)}}
					delete(args, key)
					delete(args, "description")
					delete(args, "toolSummary")
					if len(args) > 0 {
						if data, err := json.MarshalIndent(args, "", "  "); err == nil {
							sections = append(sections, toolCodeSection{label: "其他参数", language: "json", text: string(data)})
						}
					}
					return sections
				}
			}
		}
	} else if label == "命令" {
		language = "bash"
	} else if t.kind == agentrun.KindFileChange {
		if strings.Contains(body, "@@") || strings.HasPrefix(body, "diff ") || strings.HasPrefix(body, "--- ") {
			language = "diff"
		}
	}
	return []toolCodeSection{{label: label, language: language, text: body}}
}

func mobileToolResultLanguage(t message, result string) string {
	clean := strings.TrimSpace(result)
	if json.Valid([]byte(clean)) {
		return "json"
	}
	if strings.Contains(clean, "@@") && (strings.Contains(clean, "\n+") || strings.Contains(clean, "\n-")) {
		return "diff"
	}
	_, body, icon := mobileToolDisplay(t)
	if icon != "book-open" {
		return "text"
	}
	var args map[string]any
	if json.Unmarshal([]byte(body), &args) == nil {
		for _, key := range []string{"file_path", "filePath", "path", "Path"} {
			if p, ok := args[key].(string); ok {
				languages := map[string]string{
					".go": "go", ".py": "python", ".js": "javascript", ".ts": "typescript",
					".tsx": "tsx", ".jsx": "jsx", ".sh": "bash", ".json": "json",
					".yaml": "yaml", ".yml": "yaml", ".sql": "sql", ".html": "html",
					".css": "css", ".toml": "toml", ".md": "markdown",
				}
				if lang := languages[strings.ToLower(filepath.Ext(p))]; lang != "" {
					return lang
				}
			}
		}
	}
	return "text"
}

func mobileToolDuration(t message) string {
	if t.kind != agentrun.KindToolUse || t.at.IsZero() || len(t.details) == 0 {
		return ""
	}
	end := t.details[len(t.details)-1].at
	if end.Before(t.at) {
		return ""
	}
	d := end.Sub(t.at)
	switch {
	case d < time.Second:
		if d <= 0 {
			return ""
		}
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
	}
	s := int(d.Round(time.Second).Seconds())
	return fmt.Sprintf("%dm %ds", s/60, s%60)
}

type mobileProcessSummary struct {
	active       bool
	liveThinking bool
	tools        int
	thoughts     int
	failed       int
	stepsDone    int
	stepsTotal   int
	duration     string
}

func processSummary(m message) mobileProcessSummary {
	var s mobileProcessSummary
	s.active = m.activeProcess
	var start, end time.Time
	record := func(at time.Time) {
		if at.IsZero() {
			return
		}
		if start.IsZero() || at.Before(start) {
			start = at
		}
		if end.IsZero() || at.After(end) {
			end = at
		}
	}
	record(m.at)
	for _, t := range m.tools {
		record(t.at)
		switch t.kind {
		case agentrun.KindToolUse, agentrun.KindFileChange, agentrun.KindToolResult:
			s.tools++
		case agentrun.KindReasoning:
			s.thoughts++
		}
		if t.failed {
			s.failed++
		}
		for _, d := range t.details {
			record(d.at)
		}
	}
	if len(m.steps) > 0 {
		s.stepsDone, s.stepsTotal, _, _ = stepChecklistProgress(m.steps)
	}
	if s.active && len(m.tools) > 0 && m.tools[len(m.tools)-1].kind == agentrun.KindReasoning {
		s.liveThinking = true
	}
	if !s.active && !start.IsZero() && end.After(start) {
		d := end.Sub(start)
		if d >= time.Second {
			if d < time.Minute {
				s.duration = fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
			} else {
				sec := int(d.Round(time.Second).Seconds())
				s.duration = fmt.Sprintf("%dm %ds", sec/60, sec%60)
			}
		}
	}
	return s
}

func processHeaderLabel(s mobileProcessSummary) string {
	switch {
	case s.active && s.liveThinking && s.tools > 0:
		return fmt.Sprintf("思考中 · 已运行 %d 个工具", s.tools)
	case s.active && s.liveThinking:
		return "思考中…"
	case s.active && s.tools > 0:
		return fmt.Sprintf("处理中 · %d 个工具", s.tools)
	case s.active && s.stepsTotal > 0:
		return fmt.Sprintf("执行中 · %d/%d 步骤", s.stepsDone, s.stepsTotal)
	case s.active:
		return "处理中…"
	case s.tools > 0 && (s.thoughts > 0 || s.stepsTotal > 0):
		return fmt.Sprintf("工作过程 · 运行了 %d 个工具", s.tools)
	case s.tools > 0:
		return fmt.Sprintf("运行了 %d 个工具", s.tools)
	case s.stepsTotal > 0:
		return fmt.Sprintf("执行步骤 · %d/%d", s.stepsDone, s.stepsTotal)
	case s.thoughts > 0:
		return "思考过程"
	default:
		return "工作过程"
	}
}

func fencedMarkdown(language, body string) string {
	fence := "```"
	for strings.Contains(body, fence) {
		fence += "`"
	}
	return fence + language + "\n" + body + "\n" + fence
}

func (a *client) toolMarkdownDoc(key, source string) *markdown.Doc {
	if a.toolDocs == nil {
		a.toolDocs = make(map[string]*markdown.Doc)
	}
	doc := a.toolDocs[key]
	if doc == nil {
		doc = markdown.New(source).CodeBlockWrap(true)
		a.toolDocs[key] = doc
	} else if doc.Source() != source {
		if rest, ok := strings.CutPrefix(source, doc.Source()); ok {
			doc.Append(rest)
		} else {
			doc.SetSource(source)
		}
	}
	return doc
}

func previewToolLines(text string, expanded bool) (shown string, truncated bool, totalLines int) {
	lines := strings.Split(text, "\n")
	totalLines = len(lines)
	const maxLines = 10
	const maxChars = 640
	if expanded {
		return text, false, totalLines
	}
	if len(lines) > maxLines {
		shown = strings.Join(lines[:maxLines], "\n")
		truncated = true
	} else {
		shown = text
	}
	if len([]rune(shown)) > maxChars {
		runes := []rune(shown)
		shown = strings.TrimRight(string(runes[:maxChars]), " \n") + "…"
		truncated = true
	}
	return shown, truncated, totalLines
}

func (a *client) beginDocSelection(key string, doc *markdown.Doc, pos f32.Point, hasPress bool) {
	a.selection.startDoc(key, doc, pos, hasPress)
}

func (a *client) beginTouchSelection(key, raw string, fg color.NRGBA, sizeSp float32, pos f32.Point, hasPress bool) {
	a.selection.startAt(key, raw, fg, sizeSp, pos, hasPress)
}

func (a *client) renderMarkdownSelectable(cx *el.Context, key string, doc *markdown.Doc, blockGap float32) el.Element {
	// Keep horizontal rules and table borders subtle, matching desktop conversation_markdown.go.
	p := theme.Current()
	p.Border = ui.seam
	docRoot := cx.Themed(p, el.ViewFunc(func(cx *el.Context) el.Element {
		r := doc.Render(cx)
		if col, ok := r.(*el.DivEl); ok && blockGap > 0 {
			col.Gap(blockGap)
		}
		return r
	}))
	inner := el.Div().WFull().Decorate(a.longPress(cx, "msg-"+key, func(localPos, rootPos f32.Point) {
		a.beginDocSelection(key, doc, localPos, true)
		a.selection.beginLongPressSweep(localPos, rootPos)
	})).Child(docRoot)
	wrap := el.Div().WFull().Decorate(a.selection.decorateDoc(cx, key, doc, docRoot)).Child(inner)
	return wrap
}

func (a *client) lastNonQueuedIndex() int {
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].queueID == "" {
			return i
		}
	}
	return -1
}

func (a *client) activeRunSteps() (string, []stepChecklistItem) {
	if a.run.Status != "running" {
		return "", nil
	}
	lastIdx := a.lastNonQueuedIndex()
	if lastIdx < 0 {
		return "", nil
	}
	// Only dock steps while the latest turn is actively working (not already
	// answered by a final assistant message with no active process group after).
	if !a.messages[lastIdx].activeProcess {
		return "", nil
	}
	for i := lastIdx; i >= 0; i-- {
		m := a.messages[i]
		if m.label == "我" {
			break
		}
		if len(m.steps) > 0 {
			return m.key, m.steps
		}
	}
	return "", nil
}

func (a *client) isLiveStepsDocked(key string) bool {
	activeKey, items := a.activeRunSteps()
	return activeKey == key && len(items) > 0
}

func (a *client) renderStepChecklistRows(cx *el.Context, items []stepChecklistItem, maxScrollH float32) el.Element {
	list := el.Div().WFull().Gap(6).Px(12).Pt(8).Pb(10)
	if maxScrollH > 0 {
		list.ScrollY().MaxH(el.Dp(maxScrollH))
	}
	for _, item := range items {
		iconBox := el.Div().Size(el.Dp(18)).Center().NoShrink()
		switch item.Status {
		case "done":
			iconBox.Child(assets.Lucide(cx, "circle-check", 15, ui.success))
		case "in_progress":
			iconBox.Child(el.Div().Size(el.Dp(14)).Rounded(7).Bg(ui.accentSoft).Center().
				Child(el.Div().Size(el.Dp(7)).Rounded(4).Bg(ui.accent)))
		case "failed":
			iconBox.Child(assets.Lucide(cx, "triangle-alert", 15, ui.danger))
		case "skipped":
			iconBox.Child(el.Div().Size(el.Dp(14)).Rounded(7).Bg(ui.subtle).Border(1, ui.border).Center().
				Child(el.Div().W(el.Dp(6)).H(el.Dp(1.5)).Bg(ui.muted)))
		default:
			iconBox.Child(el.Div().Size(el.Dp(14)).Rounded(7).Bg(ui.surface).Border(1.5, ui.border))
		}
		textClr := ui.muted
		if item.Status == "in_progress" {
			textClr = ui.ink
		} else if item.Status == "failed" {
			textClr = ui.danger
		}
		lbl := el.Text(item.Title).TextSize(subSize).LineHeight(1.42).TextColor(textClr).Grow().W(el.Dp(0))
		if item.Status == "in_progress" {
			lbl.Medium()
		}
		list.Child(el.Div().WFull().Row().Items(el.Start).Gap(8).Py(1).Child(
			el.Div().Pt(1).NoShrink().Child(iconBox),
			lbl,
		))
	}
	return list
}

func (a *client) renderStepChecklist(cx *el.Context, key string, items []stepChecklistItem) el.Element {
	open := !(a.stepsCollapsed != nil && a.stepsCollapsed[key])
	done, total, current, failed := stepChecklistProgress(items)
	badgeColor := ui.muted
	badgeBg := ui.subtle
	if done == total && total > 0 && failed == 0 {
		badgeColor, badgeBg = ui.success, ui.successSoft
	} else if failed > 0 {
		badgeColor, badgeBg = ui.danger, ui.dangerSoft
	} else if current != "" {
		badgeColor, badgeBg = ui.accentInk, ui.accentSoft
	}
	caret := "chevron-down"
	if !open {
		caret = "chevron-right"
	}
	headerName := fmt.Sprintf("执行步骤 %d/%d", done, total)
	header := row().Name(headerName).Gap(7).Px(12).Py(9).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if a.stepsCollapsed == nil {
				a.stepsCollapsed = map[string]bool{}
			}
			a.stepsCollapsed[key] = !a.stepsCollapsed[key]
		}).
		Child(
			assets.Lucide(cx, "list-tree", 14, badgeColor),
			el.Text("执行步骤").TextSize(subSize).Medium().TextColor(ui.ink).NoShrink(),
			el.Div().Px(6).Py(1).Rounded(6).Bg(badgeBg).NoShrink().Child(
				el.Text(fmt.Sprintf("%d/%d", done, total)).Mono().TextSize(microSize).Medium().TextColor(badgeColor).MaxLines(1),
			),
		)
	if current != "" {
		header.Child(el.Text(current).TextSize(captionSize).TextColor(ui.muted).MaxLines(1).Grow().W(el.Dp(0)))
	} else if done == total && total > 0 && failed == 0 {
		header.Child(el.Text("已全部完成").TextSize(captionSize).TextColor(ui.muted).MaxLines(1).Grow().W(el.Dp(0)))
	} else {
		header.Child(el.Div().Grow().W(el.Dp(0)))
	}
	header.Child(assets.Lucide(cx, caret, 14, ui.faint))

	card := el.Div().WFull().Rounded(12).Bg(ui.surface).Border(1, ui.seam).
		Decorate(func(gtx core.C, draw func()) {
			defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(12)).Push(gtx.Ops).Pop()
			draw()
		}).Child(header)
	if open {
		card.Child(
			el.Div().H(el.Dp(1)).WFull().Bg(ui.seam),
			a.renderStepChecklistRows(cx, items, 0),
		)
	}
	return card
}

// renderLiveStepsDock pins the currently running turn's AGY/ACP/Claude todo
// steps cleanly above the composer dock (matching desktop liveStepsDock).
func (a *client) renderLiveStepsDock(cx *el.Context) el.Element {
	key, items := a.activeRunSteps()
	if len(items) == 0 {
		return nil
	}
	_, vh := cx.ViewportSize()
	compactIME := vh > 0 && vh < 560
	open := !compactIME && !(a.liveStepsCollapsed != nil && a.liveStepsCollapsed[key])
	done, total, current, failed := stepChecklistProgress(items)
	badgeColor, badgeBg := ui.accentInk, ui.accentSoft
	if done == total && total > 0 && failed == 0 {
		badgeColor, badgeBg = ui.success, ui.successSoft
	} else if failed > 0 {
		badgeColor, badgeBg = ui.danger, ui.dangerSoft
	}
	caret := "chevron-down"
	if !open {
		caret = "chevron-up"
	}
	summary := fmt.Sprintf("执行步骤 %d/%d", done, total)
	if current != "" {
		summary += " · " + current
	}
	header := row().Name(summary).Gap(7).MinH(el.Dp(38)).Px(12).Py(7).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if a.liveStepsCollapsed == nil {
				a.liveStepsCollapsed = map[string]bool{}
			}
			a.liveStepsCollapsed[key] = !a.liveStepsCollapsed[key]
		}).
		Child(
			assets.Lucide(cx, "list-tree", 14, badgeColor),
			el.Text("执行步骤").TextSize(subSize).Medium().TextColor(ui.ink).NoShrink(),
			el.Div().Px(6).Py(1).Rounded(6).Bg(badgeBg).NoShrink().Child(
				el.Text(fmt.Sprintf("%d/%d", done, total)).Mono().TextSize(microSize).Medium().TextColor(badgeColor).MaxLines(1),
			),
		)
	if current != "" {
		header.Child(el.Text(current).TextSize(captionSize).TextColor(ui.muted).MaxLines(1).Grow().W(el.Dp(0)))
	} else if done == total && total > 0 && failed == 0 {
		header.Child(el.Text("已全部完成").TextSize(captionSize).TextColor(ui.muted).MaxLines(1).Grow().W(el.Dp(0)))
	} else {
		header.Child(el.Div().Grow().W(el.Dp(0)))
	}
	header.Child(assets.Lucide(cx, caret, 14, ui.muted))

	card := el.Div().WFull().Rounded(13).Bg(ui.surface).Border(1, ui.border).Shadow(theme.ElevationSm).
		Decorate(func(gtx core.C, draw func()) {
			defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(13)).Push(gtx.Ops).Pop()
			draw()
		}).Child(header)
	if open {
		card.Child(
			el.Div().H(el.Dp(1)).WFull().Bg(ui.seam),
			a.renderStepChecklistRows(cx, items, 156),
		)
	}
	return card
}

func (a *client) toggleToolRow(key string) {
	if a.toolRowOpen == nil {
		a.toolRowOpen = map[string]bool{}
	}
	a.toolRowOpen[key] = !a.toolRowOpen[key]
}

func (a *client) renderToolCodeBlock(cx *el.Context, key string, sec toolCodeSection) el.Element {
	isFull := a.fullTools[key]
	shown, truncated, totalLines := previewToolLines(cleanDisplayText(sec.text), isFull)
	doc := a.toolMarkdownDoc("tool-"+key, fencedMarkdown(sec.language, shown))
	col := el.Div().WFull().Gap(4).Child(
		el.Text(sec.label).TextSize(microSize).Medium().TextColor(ui.muted),
		a.renderMarkdownSelectable(cx, "tool-"+key, doc, 0),
	)
	if truncated || isFull {
		toggleText := fmt.Sprintf("展开全部（%d 行）", totalLines)
		if isFull {
			toggleText = "收起"
		}
		col.Child(row().Justify(el.Start).Child(
			row().Px(6).Py(2).Rounded(6).
				Active(func(s *el.Style) { s.Bg(ui.subtle) }).
				OnClick(func() {
					if a.fullTools == nil {
						a.fullTools = map[string]bool{}
					}
					a.fullTools[key] = !a.fullTools[key]
				}).
				Child(el.Text(toggleText).TextSize(microSize).Medium().TextColor(ui.accentInk)),
		))
	}
	return col
}

func (a *client) renderProcessToolCard(cx *el.Context, items []message, active, isTail bool) el.Element {
	card := el.Div().WFull().Bg(ui.surface).Border(1, ui.seam).Rounded(11).
		Decorate(func(gtx core.C, draw func()) {
			defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(11)).Push(gtx.Ops).Pop()
			draw()
		})
	for i := range items {
		t := items[i]
		if i > 0 {
			card.Child(el.Div().H(el.Dp(1)).WFull().Bg(ui.seam))
		}
		if t.assistant {
			// Standalone desktop screenshot artifact rendered lazily inside the card.
			if segs := splitMarkdownImages(t.body); len(segs) > 0 {
				box := el.Div().WFull().P(10).Gap(8)
				for si, seg := range segs {
					if seg.isImage {
						box.Child(a.renderLazyImageCard(cx, seg.src, seg.alt, false))
						continue
					}
					segKey := fmt.Sprintf("%s-seg-%d", t.key, si)
					doc := a.toolMarkdownDoc("tool-"+segKey, seg.text)
					box.Child(a.renderMarkdownSelectable(cx, segKey, doc, 8))
				}
				card.Child(box)
				continue
			}
			if t.doc == nil {
				t.doc = a.document(t.body)
			}
			card.Child(el.Div().WFull().P(10).Child(a.renderMarkdownSelectable(cx, t.key, t.doc, 8)))
			continue
		}
		open := a.toolRowOpen[t.key]
		title, body, icon := mobileToolDisplay(t)
		running := active && isTail && i == len(items)-1 && t.kind == agentrun.KindToolUse && !t.settled && !t.failed
		caret := "chevron-right"
		if open {
			caret = "chevron-down"
		}
		titleColor := ui.muted
		if open {
			titleColor = ui.ink
		}
		key := t.key
		headRow := row().Name(title).Gap(8).MinH(el.Dp(38)).Px(11).Py(7).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(func() { a.toggleToolRow(key) }).
			Child(
				assets.Lucide(cx, icon, 15, ui.muted),
				el.Text(title).TextSize(subSize).Medium().TextColor(titleColor).MaxLines(1).Grow().W(el.Dp(0)),
			)
		if t.failed {
			headRow.Child(assets.Lucide(cx, "triangle-alert", 13, ui.danger))
		} else if running {
			headRow.Child(el.Div().Size(el.Dp(6)).Rounded(3).Bg(ui.accent))
		}
		if dur := mobileToolDuration(t); dur != "" {
			headRow.Child(el.Text(dur).TextSize(microSize).TextColor(ui.faint).NoShrink())
		}
		headRow.Child(assets.Lucide(cx, caret, 14, ui.faint))

		itemEl := el.Div().WFull().Child(headRow)
		if t.failed {
			itemEl.Bg(ui.dangerSoft)
		} else if open {
			itemEl.Bg(ui.surface)
		}
		if open {
			label := "参数"
			if icon == "square-terminal" {
				label = "命令"
			}
			if t.kind == agentrun.KindToolResult {
				label = "结果"
			}
			detailBox := el.Div().WFull().Gap(10).Px(11).Pt(9).Pb(11).Bg(ui.surface)
			if t.kind == agentrun.KindToolUse && strings.HasSuffix(title, "参数未保存") {
				detailBox.Child(el.Text("这条记录未保存工具参数").TextSize(captionSize).TextColor(ui.muted))
			} else {
				for si, sec := range mobileToolCodeSections(t, label, body) {
					detailBox.Child(a.renderToolCodeBlock(cx, fmt.Sprintf("%s/cmd/%d", t.key, si), sec))
				}
			}
			for ri, res := range t.details {
				if strings.TrimSpace(res.text) != "" {
					lang := mobileToolResultLanguage(t, res.text)
					detailBox.Child(a.renderToolCodeBlock(cx, fmt.Sprintf("%s/res/%d", t.key, ri), toolCodeSection{
						label:    "结果",
						language: lang,
						text:     res.text,
					}))
				}
			}
			itemEl.Child(el.Div().H(el.Dp(1)).WFull().Bg(ui.seam), detailBox)
		}
		card.Child(itemEl)
	}
	return card
}

func (a *client) renderProcessGroup(cx *el.Context, m *message) el.Element {
	key := m.key
	if len(m.tools) == 0 && a.isLiveStepsDocked(key) {
		return el.Div().Hidden(true)
	}
	sum := processSummary(*m)
	open, overridden := a.expanded[key]
	if !overridden {
		open = sum.active
	}
	caret := "chevron-right"
	if open {
		caret = "chevron-down"
	}
	label := processHeaderLabel(sum)
	trigger := row().Name(label).Gap(5).MinH(el.Dp(30)).Py(4).Px(2).NoShrink().
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if a.expanded == nil {
				a.expanded = map[string]bool{}
			}
			a.expanded[key] = !open
		}).
		Child(el.Text(label).TextSize(subSize).TextColor(ui.muted).MaxLines(1))
	if sum.stepsTotal > 0 && sum.tools > 0 {
		trigger.Child(
			el.Text("·").TextSize(captionSize).TextColor(ui.faint),
			el.Text(fmt.Sprintf("%d/%d 步骤", sum.stepsDone, sum.stepsTotal)).TextSize(captionSize).TextColor(ui.faint).MaxLines(1),
		)
	}
	if !sum.active && sum.duration != "" {
		trigger.Child(
			el.Text("·").TextSize(captionSize).TextColor(ui.faint),
			el.Text(sum.duration).TextSize(captionSize).TextColor(ui.faint).MaxLines(1),
		)
	}
	if sum.failed > 0 {
		trigger.Child(
			el.Text("·").TextSize(captionSize).TextColor(ui.faint),
			el.Text(fmt.Sprintf("%d 失败", sum.failed)).TextSize(captionSize).Medium().TextColor(ui.danger).MaxLines(1),
		)
	}
	trigger.Child(assets.Lucide(cx, caret, 14, ui.faint))

	header := row().Gap(10).Pb(2).Child(
		trigger,
		el.Div().Grow().W(el.Dp(0)).H(el.Dp(1)).Bg(ui.seam),
	)
	group := el.Div().WFull().Gap(8).Child(header)
	if !open {
		return group
	}
	if len(m.steps) > 0 && !a.isLiveStepsDocked(key) {
		group.Child(a.renderStepChecklist(cx, key, m.steps))
	}
	if len(m.tools) == 0 {
		return group
	}

	if sum.thoughts == 0 {
		group.Child(a.renderProcessToolCard(cx, m.tools, sum.active, true))
		return group
	}

	// Desktop-style chronological timeline with a subtle vertical rail when
	// reasoning prose accompanies tool calls.
	railColor := ui.seam
	timeline := el.Div().WFull().Gap(8).Pl(12).Pt(2).Pb(4).
		Decorate(func(gtx core.C, draw func()) {
			draw()
			x := gtx.Dp(4)
			w := max(1, gtx.Dp(1))
			top := gtx.Dp(4)
			bottom := gtx.Constraints.Max.Y - gtx.Dp(4)
			if bottom > top {
				paint.FillShape(gtx.Ops, railColor, clip.Rect(image.Rect(x, top, x+w, bottom)).Op())
			}
		})
	for i := 0; i < len(m.tools); {
		if m.tools[i].kind == agentrun.KindReasoning {
			prose := el.Div().WFull().Gap(6).Px(2).Py(2)
			for i < len(m.tools) && m.tools[i].kind == agentrun.KindReasoning {
				txt := cleanDisplayText(strings.TrimSpace(m.tools[i].body))
				if txt != "" {
					prose.Child(el.Text(txt).TextSize(subSize).LineHeight(1.55).TextColor(ui.muted))
				}
				i++
			}
			timeline.Child(prose)
			continue
		}
		start := i
		for i < len(m.tools) && m.tools[i].kind != agentrun.KindReasoning {
			i++
		}
		timeline.Child(a.renderProcessToolCard(cx, m.tools[start:i], sum.active, i == len(m.tools)))
	}
	group.Child(timeline)
	return group
}

func (a *client) renderFloatingSelectionPill(cx *el.Context) el.Element {
	if !a.selection.active || a.selection.drag != 0 || a.selection.selectedText() == "" {
		return nil
	}
	pillBtn := func(label string, accent bool, fn func()) el.Element {
		fg := ui.ink
		if accent {
			fg = ui.accentInk
		}
		txt := el.Text(label).TextSize(subSize).TextColor(fg)
		if accent {
			txt.Bold()
		} else {
			txt.Medium()
		}
		return row().Name(label).Px(16).H(el.Dp(40)).Rounded(20).Justify(el.Center).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(fn).
			Child(txt)
	}
	pill := row().Gap(0).Px(4).Rounded(22).Bg(ui.surface).Border(1, ui.seam).Shadow(theme.ElevationMd).Child(
		pillBtn("复制", true, func() {
			if sel := a.selection.selectedText(); sel != "" {
				el.WriteClipboard(sel)
				a.selection.clear()
				a.showToast("已复制")
			}
		}),
		el.Div().W(el.Dp(1)).H(el.Dp(18)).Bg(ui.seam),
		pillBtn("全选", false, func() { a.selection.selectAll() }),
	)

	// Position directly above the selection (like Android ActionMode.TYPE_FLOATING),
	// flipping cleanly below if near the top edge and clamping inside viewport bounds.
	scale := cx.PixelScale()
	if scale <= 0 {
		scale = 1
	}
	const pillW = float32(138)
	const pillH = float32(42)
	viewW, viewH := cx.ViewportSize()
	if a.selection.viewSize.X > 0 {
		viewW = float32(a.selection.viewSize.X) / scale
		viewH = float32(a.selection.viewSize.Y) / scale
	}
	topDp := float32(10)
	leftDp := max(12, (viewW-pillW)*0.5)
	if a.selection.hasSelRect {
		r := a.selection.selViewRect
		cxDp := float32(r.Min.X+r.Max.X) * 0.5 / scale
		topEdge := float32(r.Min.Y) / scale
		botEdge := float32(r.Max.Y) / scale
		leftDp = max(12, min(viewW-pillW-12, cxDp-pillW*0.5))
		if topEdge-pillH-12 >= 8 {
			topDp = topEdge - pillH - 12
		} else if botEdge+34+pillH <= viewH-8 {
			topDp = botEdge + 34
		} else {
			topDp = 10
		}
		topDp = max(8, min(max(8, viewH-pillH-8), topDp))
	}
	return el.Div().Absolute().Top(topDp).Left(leftDp).Child(pill)
}

const sentPreviewLines = 6

// Stop at a grapheme boundary so a preview never splits a composed character.
func sentPreview(text string) (string, bool) {
	const maxChars = 160
	lines, chars := 1, 0
	g := graphemes.FromString(text)
	for g.Next() {
		if g.Value() == "\n" {
			lines++
		} else {
			chars++
		}
		if lines > sentPreviewLines || chars > maxChars {
			return strings.TrimSpace(text[:g.Start()]) + "…", true
		}
	}
	return text, false
}

func (a *client) sentToggle(cx *el.Context, key string, expanded bool) el.Element {
	label, icon := "展开全文", "chevron-down"
	if expanded {
		label, icon = "收起", "chevron-up"
	}
	return row().Name(label).MinH(el.Dp(32)).Gap(4).Items(el.Center).
		OnClick(func() {
			if a.expanded == nil {
				a.expanded = make(map[string]bool)
			}
			a.expanded[key] = !expanded
			a.scroll.Invalidate(key)
			a.scroll.ScrollToMessage(key)
		}).
		Child(el.Text(label).Medium().TextSize(captionSize).TextColor(ui.bubbleHandle),
			assets.Lucide(cx, icon, 14, ui.bubbleHandle))
}

func (a *client) row(cx *el.Context, i int) el.Element {
	content := a.messageRow(cx, i)
	width, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(width)
	if wide {
		extraX := max(float32(0), a.detailInsetX(cx, conversationReadingMaxW, 24)-16)
		wrap := el.Div().WFull().Px(extraX).Child(content)
		if i == 0 {
			wrap.Pt(10)
		}
		if i == len(a.messages)-1 {
			wrap.Pb(14)
		}
		return wrap
	}
	// Only the first message needs clearance on phone. History scrolls under the glass.
	if i == 0 {
		content = el.Div().WFull().Pt(conversationHeaderHeight - 10).Child(content)
	}
	if i == len(a.messages)-1 && usageForSession(a.run).total > 0 {
		return el.Div().WFull().Pb(24).Child(content)
	}
	return content
}

func (a *client) messageRow(cx *el.Context, i int) el.Element {
	m := &a.messages[i]
	if m.key == "earlier" {
		return secondaryButton("加载更早的消息", func() { a.read(true) })
	}
	if isProcessGroup(*m) {
		elRow := a.renderProcessGroup(cx, m)
		if i > 0 && a.messages[i-1].label == "我" {
			return el.Div().WFull().Pt(8).Child(elRow)
		}
		return elRow
	}

	if m.assistant {
		// Match desktop OneCatch: clean full-width Markdown prose with 14dp
		// block rhythm directly on the canvas, true in-place selection, and
		// on-demand lazy-loaded remote images when the reply embeds images.
		var body *el.DivEl
		if segs := splitMarkdownImages(m.body); len(segs) > 0 {
			body = el.Div().WFull().Px(2).Gap(10)
			for si, seg := range segs {
				if seg.isImage {
					body.Child(a.renderLazyImageCard(cx, seg.src, seg.alt, false))
					continue
				}
				segKey := fmt.Sprintf("%s-seg-%d", m.key, si)
				doc := a.toolMarkdownDoc("msg-"+segKey, seg.text)
				body.Child(a.renderMarkdownSelectable(cx, segKey, doc, 14))
			}
		} else {
			if m.doc == nil {
				m.doc = a.document(m.body)
			}
			body = el.Div().WFull().Px(2).Child(a.renderMarkdownSelectable(cx, m.key, m.doc, 14))
		}
		if i > 0 && a.messages[i-1].label == "我" {
			body.Pt(8)
		}
		return body
	}

	if m.question != nil {
		return a.questionCard(cx, m.question)
	}
	switch m.label {
	case "我":
		key := m.key
		bodyText := cleanDisplayText(m.body)
		attGrid := a.renderMessageAttachments(cx, m.attachments, true)
		bubblePl := float32(48)
		if w, _ := a.usableSize(cx); a.usesWorkspaceShell(w) {
			readW := min(conversationReadingMaxW, a.detailPaneWidth(cx)-48)
			bubblePl = max(float32(72), min(float32(200), readW*0.26))
		}
		wrap := el.Div().Pl(bubblePl).Items(el.End)
		if i > 0 && a.messages[i-1].label != "我" {
			wrap.Pt(10)
		}
		if a.selection.active && a.selection.key == key {
			selBubble := el.Div().Px(16).Py(11).Gap(8).
				RoundedCorners(18, 6, 18, 18).
				Bg(ui.bubbleBg).Border(1, ui.bubbleBorder).Shadow(theme.ElevationSm)
			if attGrid != nil {
				selBubble.Child(attGrid)
			}
			selBubble.Child(a.selection.widget(cx))
			return wrap.Child(selBubble)
		}
		bubble := el.Div().Px(16).Py(11).Gap(8).
			RoundedCorners(18, 6, 18, 18).
			Bg(ui.bubbleBg).Border(1, ui.bubbleBorder).Shadow(theme.ElevationSm)
		if attGrid != nil {
			bubble.Child(attGrid)
		}
		if bodyText != "" {
			preview, long := sentPreview(bodyText)
			expanded := a.expanded[key]
			shown, maxLines := bodyText, 0
			if long && !expanded {
				shown, maxLines = preview, sentPreviewLines
			}
			bubble.Child(
				el.Div().Decorate(a.longPress(cx, "msg-"+key, func(localPos, rootPos f32.Point) {
					a.selection.startAtStyled(key, bodyText, ui.bubbleInk, ui.bubbleSelBg, ui.bubbleHandle, bodySize, localPos, true)
					a.selection.beginLongPressSweep(localPos, rootPos)
				})).Child(el.Text(shown).MaxLines(maxLines).TextSize(bodySize).TextColor(ui.bubbleInk).LineHeight(1.48)),
			)
			if long {
				bubble.Child(a.sentToggle(cx, key, expanded))
			}
		}
		return wrap.Child(bubble)

	case "待发送":
		key := m.key
		queueID := m.queueID
		bodyText := cleanDisplayText(m.body)
		attGrid := a.renderMessageAttachments(cx, m.attachments, false)
		if a.selection.active && a.selection.key == key {
			selCard := el.Div().Px(14).Py(11).Rounded(14).Bg(ui.surface).Border(1, ui.seam).Gap(7).Child(
				row().MinH(el.Dp(24)).Gap(6).Child(
					assets.Lucide(cx, "clock", 13, ui.muted),
					el.Text("待发送").TextSize(microSize).Medium().TextColor(ui.muted).Grow(),
				),
			)
			if attGrid != nil {
				selCard.Child(attGrid)
			}
			selCard.Child(a.selection.widget(cx))
			return el.Div().Pl(36).Items(el.End).Child(selCard)
		}
		editBtn := row().Name("编辑待发送消息").Gap(4).Px(7).H(el.Dp(24)).Rounded(8).
			Bg(ui.subtle).
			Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
			OnClick(func() {
				if !a.busy && queueID != "" {
					a.openQueuedEdit(queueID, bodyText)
				}
			}).
			Child(
				assets.Lucide(cx, "square-pen", 12, ui.accentInk),
				el.Text("编辑").TextSize(microSize).Medium().TextColor(ui.accentInk),
			)
		header := row().Gap(6).Child(
			assets.Lucide(cx, "clock", 13, ui.muted),
			el.Text("待发送").TextSize(microSize).Medium().TextColor(ui.muted).Grow(),
		)
		if m.canSteer && queueID != "" {
			header.Child(row().Name("调整方向").Px(8).MinH(el.Dp(32)).Rounded(8).Bg(ui.subtle).
				Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
				OnClick(func() { a.steerQueued(queueID) }).
				Child(el.Text("调整方向").TextSize(microSize).Medium().TextColor(ui.accentInk)))
		}
		header.Child(editBtn)
		qCard := el.Div().Px(14).Py(11).Rounded(14).Bg(ui.surface).Border(1, ui.seam).Gap(7).
			Child(header)
		if attGrid != nil {
			qCard.Child(attGrid)
		}
		if bodyText != "" {
			qCard.Child(
				el.Div().
					Active(func(s *el.Style) { s.Bg(ui.subtle) }).
					OnClick(func() {
						if !a.busy && queueID != "" {
							a.openQueuedEdit(queueID, bodyText)
						}
					}).
					Decorate(a.longPress(cx, "msg-"+key, func(localPos, rootPos f32.Point) {
						a.beginTouchSelection(key, bodyText, ui.ink, bodySize, localPos, true)
						a.selection.beginLongPressSweep(localPos, rootPos)
					})).
					Child(el.Text(bodyText).TextSize(bodySize).TextColor(ui.ink).LineHeight(1.45)),
			)
		}
		return el.Div().Pl(36).Items(el.End).Child(qCard)

	case "请求授权":
		approval := el.Div().Rounded(14).Bg(ui.warningSoft).Border(1, ui.warningBorder).P(14).Gap(10)
		approval.Child(
			row().Gap(8).Child(
				row().Gap(5).Px(8).Py(3).Rounded(8).Bg(ui.surface).Border(1, ui.warningBorder).Child(
					assets.Lucide(cx, "shield-alert", 13, ui.warning),
					el.Text("需要你的明确授权").TextSize(microSize).Medium().TextColor(ui.warning),
				),
				el.Text(m.permTitle).Bold().TextSize(subSize).TextColor(ui.ink).MaxLines(1).Grow().W(el.Dp(0)),
			),
		)
		if m.permDesc != "" {
			approval.Child(el.Text(m.permDesc).TextSize(subSize).TextColor(ui.muted).LineHeight(1.45))
		}
		if m.permCmd != "" {
			key := "perm-" + m.key
			cmdText := strings.TrimPrefix(m.permCmd, "$ ")
			lang := "bash"
			if strings.HasPrefix(strings.TrimSpace(cmdText), "{") {
				lang = "json"
			}
			doc := a.toolMarkdownDoc("tool-"+key, fencedMarkdown(lang, cmdText))
			approval.Child(a.renderMarkdownSelectable(cx, key, doc, 0))
		}
		if m.permNote != "" {
			approval.Child(note(m.permNote))
		}
		if m.permission != "" && !a.stale && !a.busy {
			permID := m.permission
			approval.Child(
				row().Gap(10).Pt(2).Child(
					secondaryButton("拒绝", func() { a.control(permID, "deny") }).Grow().W(el.Dp(0)),
					primaryButton("允许一次", func() { a.control(permID, "allow_once") }, false).MinH(el.Dp(44)).Grow().W(el.Dp(0)),
				),
			)
		}
		return approval

	case "错误":
		key := m.key
		errText := cleanDisplayText(m.body)
		card := el.Div().Rounded(14).Bg(ui.dangerSoft).Border(1, ui.dangerBorder).P(14).Gap(8).Child(
			row().Gap(6).Child(
				assets.Lucide(cx, "triangle-alert", 15, ui.danger),
				el.Text("运行出错").Bold().TextSize(subSize).TextColor(ui.danger),
			),
		)
		if a.selection.active && a.selection.key == key {
			card.Child(a.selection.widget(cx))
		} else {
			card.Child(
				el.Div().Decorate(a.longPress(cx, "msg-"+key, func(localPos, rootPos f32.Point) {
					a.beginTouchSelection(key, errText, ui.ink, subSize, localPos, true)
					a.selection.beginLongPressSweep(localPos, rootPos)
				})).Child(el.Text(errText).TextSize(subSize).TextColor(ui.ink).LineHeight(1.45)),
			)
		}
		return card
	}

	return el.Div().Rounded(14).Bg(ui.surface).Border(1, ui.seam).P(14).Gap(6).Child(
		el.Text(m.label).TextSize(captionSize).TextColor(ui.muted).Bold(),
		el.Text(cleanDisplayText(m.body)).TextSize(bodySize).TextColor(ui.ink).LineHeight(1.45),
	)
}

func (a *client) replyHint() string {
	run := a.run
	if p := a.replyProfile; p != nil {
		run.Model = cmp.Or(strings.TrimSpace(run.Model), p.model)
		if v := strings.TrimSpace(run.ReasoningEffort); v == "" || strings.EqualFold(v, "default") {
			run.ReasoningEffort = p.effort
		}
	}
	return replyPlaceholder(run)
}

func replyPlaceholder(run mobile.RunView) string {
	model := cmp.Or(strings.TrimSpace(run.Model), "默认模型")
	effort := strings.TrimSpace(run.ReasoningEffort)
	switch strings.ToLower(effort) {
	case "", "default":
		if strings.TrimSpace(run.Model) == "" {
			return model
		}
		return model + " · 默认"
	case "ultra":
		return model + " · Ultra"
	default:
		return model + " · " + effortDisplayLabel(effort)
	}
}

type replyGrowth struct {
	id     string
	target float32
	height el.AnimatedFloat
}

// Animate the viewport only. The editor keeps its natural AutoGrow height
// so wrapping, caret placement and IME state stay independent of the tween.
func (g *replyGrowth) wrap(cx *el.Context, id string, input *el.InputEl) *el.DivEl {
	if g.id != id {
		*g = replyGrowth{id: id}
	}
	box := el.Div().Grow().W(el.Dp(0)).Reveal(1).Child(input)
	transition := el.Tween(130*time.Millisecond, el.EaseOut)
	if g.target > 0 && !el.ReducedMotion() {
		box.H(el.Dp(g.height.Sample(cx, g.target, transition)))
	}
	return box.Decorate(func(gtx core.C, draw func()) {
		draw()
		if !gtx.Enabled() {
			return
		}
		_, h := cx.LayoutSize(input)
		if h <= 0 {
			return
		}
		if g.target == 0 || el.ReducedMotion() {
			g.height.Set(h)
		} else if h != g.target {
			// Start on the measurement frame so the next frame already moves.
			g.height.Sample(cx, h, transition)
		}
		g.target = h
	})
}

const conversationHeaderHeight = 64

func conversationGlass(surface *el.DivEl) *el.DivEl {
	tint := ui.surface
	tint.A = 138
	if ui.dark {
		tint.A = 164
	}
	return surface.Glass().GlassTint(tint).GlassClarity(0.34).GlassSpecular(-0.4, -0.9).
		Active(func(s *el.Style) { s.GlassBoost(0.35) })
}

func (a *client) conversationHeader(cx *el.Context) el.Element {
	open := func() {
		if !a.busy {
			a.openRunMenu(a.run, true)
		}
	}
	status, fg, _ := statusMeta(a.run.Status)
	width, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(width)

	// Tablet / iPad: full-width docked 56dp toolbar with crisp bottom hairline,
	// branch badge, inline session token chip, refresh, and session actions.
	if wide {
		dw := a.detailPaneWidth(cx)
		meta := row().Gap(6).Child(
			el.Div().W(el.Dp(6)).H(el.Dp(6)).NoShrink().Rounded(3).Bg(fg),
			el.Text(status).Medium().TextSize(microSize).TextColor(fg).NoShrink(),
			el.Text("· "+agentName(string(a.run.Runtime))+" · "+a.projectName(a.run.WorkspaceID)).
				MaxLines(1).TextSize(microSize).TextColor(ui.muted),
		)
		branch := strings.TrimSpace(a.run.Branch)
		if branch == "" && a.run.Worktree != nil {
			branch = strings.TrimSpace(a.run.Worktree.Branch)
		}
		if branch != "" && dw >= 540 {
			meta.Child(
				row().Gap(4).Px(6).Py(1).Rounded(5).Bg(ui.subtle).NoShrink().Child(
					assets.Lucide(cx, "git-branch", 10, ui.accentInk),
					el.Text(branch).Mono().TextSize(10).TextColor(ui.muted).MaxLines(1).MaxW(el.Dp(160)),
				),
			)
		}
		titleCol := el.Div().Grow().W(el.Dp(0)).Gap(2).Justify(el.Center).
			Px(6).Py(4).Rounded(8).Name("会话详情").
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(open).
			Child(
				el.Text(title(a.run)).Bold().MaxLines(1).TextSize(taskTitleSize).TextColor(ui.ink),
				meta,
			)
		right := row().Gap(4).NoShrink()
		if usage := usageForSession(a.run); !a.stale && !a.confirmStop && usage.total > 0 {
			right.Child(a.tabletSessionStatusChip(cx, usage, dw < 480))
		}
		right.Child(
			toolbarSpinButton(cx, "refresh-cw", "刷新会话", a.busy, func() { a.read(false) }),
			toolbarIconButton(cx, "ellipsis", "会话操作", false, open),
		)
		return tabletDetailHeader(a.sidebarToggleButton(cx), titleCol, right)
	}

	circle := func(label string) *el.DivEl {
		return conversationGlass(el.Div().W(el.Dp(44)).H(el.Dp(44)).Rounded(22).NoShrink().Center()).Name(label)
	}
	button := func(icon, label string, click func()) el.Element {
		return circle(label).OnClick(click).Child(assets.Lucide(cx, icon, 19, ui.ink))
	}
	meta := row().Gap(5).Child(
		el.Div().W(el.Dp(6)).H(el.Dp(6)).NoShrink().Rounded(3).Bg(fg),
		el.Text(status).Medium().TextSize(microSize).TextColor(fg).NoShrink(),
		el.Text("· "+agentName(string(a.run.Runtime))+" · "+a.projectName(a.run.WorkspaceID)).
			Grow().W(el.Dp(0)).MaxLines(1).TextSize(microSize).TextColor(ui.muted),
	)
	bar := row().Gap(8).Px(12).H(el.Dp(conversationHeaderHeight)).NoShrink()
	titleCol := conversationGlass(el.Div().Grow().W(el.Dp(0)).H(el.Dp(50)).Gap(2).Justify(el.Center).Rounded(25).Px(15))
	bar.Child(
		button("chevron-left", "返回", a.back),
		titleCol.Name("会话详情").OnClick(open).Child(
			el.Text(title(a.run)).Medium().MaxLines(1).TextSize(taskTitleSize).TextColor(ui.ink), meta),
	)
	if a.busy {
		bar.Child(circle("同步中").Child(syncIcon(cx, "loader-circle", true)))
	} else {
		bar.Child(button("ellipsis", "会话操作", open))
	}
	return bar
}

// Keep a stable slot so showing or dismissing a notice never changes the
// focused reply editor's sibling index. Offline, this also hosts the retry.
func (a *client) conversationNotice(cx *el.Context, padX float32) el.Element {
	slot := el.Div().NoShrink().Px(padX).Pt(4)
	if !a.stale && a.problem == "" {
		return slot.Hidden(true)
	}
	text := a.problem
	icon, ink, bg := "triangle-alert", ui.danger, ui.dangerSoft
	if a.stale {
		slot.Pb(12)
		if text == "" {
			text = "会话尚未同步"
			if a.busy {
				text = "正在同步会话…"
			}
		}
		if text == reconnectNotice || a.problem == "" {
			icon, ink, bg = "refresh-cw", ui.warning, ui.warningSoft
		}
	}
	notice := row().Gap(9).Pl(10).Rounded(16).Bg(ui.surface).Border(1, ui.seam).Child(
		el.Div().W(el.Dp(26)).H(el.Dp(26)).NoShrink().Rounded(13).Center().Bg(bg).
			Child(assets.Lucide(cx, icon, 14, ink)),
		el.Div().Grow().W(el.Dp(0)).MaxH(el.Dp(72)).ScrollY().Py(6).
			Child(el.Text(text).TextSize(captionSize).TextColor(ui.ink).LineHeight(1.4)),
	)
	if a.stale {
		notice.Child(row().Name("重新同步").NoShrink().MinH(el.Dp(44)).Px(12).Rounded(14).
			Disabled(a.busy).Active(func(s *el.Style) { s.Bg(ui.accentSoft) }).
			OnClick(func() { a.read(false) }).
			Child(el.Text("重新同步").Medium().TextSize(captionSize).TextColor(ui.accentInk)))
	} else {
		notice.Child(el.Div().Name("关闭提示").W(el.Dp(44)).H(el.Dp(44)).NoShrink().Center().Rounded(16).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(func() { a.problem = "" }).
			Child(assets.Lucide(cx, "x", 15, ui.muted)))
	}
	return slot.Child(notice)
}

func (a *client) renderConversation(cx *el.Context, root *el.DivEl) {
	width, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(width)
	padX := float32(12)
	if wide {
		padX = a.detailInsetX(cx, conversationReadingMaxW, 24)
	}
	bar := a.conversationHeader(cx)
	if wide {
		root.Child(bar)
	}
	if a.opening {
		if !wide {
			root.Child(bar)
		}
		// Avoid flashing a loading card when the transcript arrives during entry.
		opacity := float32(1)
		if a.detailSlide.active {
			opacity = max(0, (a.detailSlide.position-0.75)*4)
		}
		root.Child(el.Div().Grow().Opacity(opacity).Items(el.Center).Justify(el.Center).Gap(10).Child(
			el.Div().W(el.Dp(44)).H(el.Dp(44)).Rounded(14).Bg(ui.surface).Border(1, ui.seam).Center().Child(
				assets.Lucide(cx, "loader-circle", 20, ui.accentInk),
			),
			note("正在加载会话…"),
		))
		return
	}

	usage := usageForSession(a.run)
	showFloatingUsage := !wide && !a.stale && !a.confirmStop && usage.total > 0
	a.scroll.LatestButton(!showFloatingUsage)
	scrollBox := el.Div().WFull().HFull().Decorate(a.dismissSel.decorate(
		func() bool {
			return a.selection.active && a.selection.drag == 0 && time.Since(a.selection.startedAt) > 160*time.Millisecond
		},
		func() { a.selection.clear() },
	)).Child(a.scroll.Render(cx))
	scrollArea := el.Div().Grow().H(el.Dp(0)).Child(scrollBox)
	if !wide {
		if barDiv, ok := bar.(*el.DivEl); ok {
			scrollArea.Child(barDiv.Absolute().Top(0).Left(0).Right(0))
		}
	}
	if showFloatingUsage {
		scrollArea.Child(a.sessionStatusBar(cx, usage))
	}
	if loupe := a.selection.magnifierOverlay(); loupe != nil {
		scrollArea.Child(loupe)
	}
	if pill := a.renderFloatingSelectionPill(cx); pill != nil {
		scrollArea.Child(pill)
	}

	root.Child(scrollArea)
	if a.stale {
		root.Child(a.conversationNotice(cx, padX))
		return
	}

	// Keep a stable sibling slot before the composer dock so toggling live
	// steps never shifts Keel's state key on the focused reply TextArea.
	liveDock := a.renderLiveStepsDock(cx)
	stepsSlot := el.Div().NoShrink().Bg(ui.canvas).Px(padX).Pt(6).Pb(2).Hidden(liveDock == nil)
	if liveDock != nil {
		stepsSlot.Child(liveDock)
	}
	root.Child(stepsSlot, a.conversationNotice(cx, padX))

	if a.run.Status == "running" && a.confirmStop {
		confirmCard := el.Div().NoShrink().Bg(ui.canvas).Px(padX).Pt(4).Pb(14).Child(
			row().Gap(10).Px(14).Py(11).Rounded(16).Bg(ui.dangerSoft).Border(1, ui.dangerBorder).Child(
				assets.Lucide(cx, "triangle-alert", 17, ui.danger),
				el.Text("中断当前任务？").Bold().TextSize(subSize).TextColor(ui.ink).Grow(),
				secondaryButton("取消", func() { a.confirmStop = false }).MinH(el.Dp(38)).Px(12),
				dangerButton("确认中断", func() { a.control("", "") }).MinH(el.Dp(38)),
			),
		)
		root.Child(confirmCard)
		return
	}

	sendLabel := "发送"
	if a.run.Status == "running" {
		sendLabel = "排队"
	}

	// Keep left padding >= 8dp so Keel's empty-field caret (drawn 2..3.5dp
	// left of inner.Min.X beside placeholder text) is never clipped away.
	replyID := "reply-" + a.run.ID
	maxGrowLines := 3
	if wide {
		maxGrowLines = 5
	}
	placeholder := a.replyHint()
	if wide {
		placeholder = "继续追问、补充要求或粘贴代码…"
	}
	input := el.TextArea().
		ID(replyID).Name("追加指令").Bind(&a.draft).
		Placeholder(placeholder).ReadOnly(a.busy).AutoGrow(1, maxGrowLines).
		TextSize(bodySize).TextColor(ui.ink).
		MinH(el.Dp(36)).Pl(8).Pr(4).Py(7).
		Bg(transparent()).Border(0, transparent()).
		FocusStyle(func(s *el.Style) { s.Bg(transparent()).BorderColor(transparent()) }).
		WFull().NoShrink()
	a.attachInputTouch(cx, input, inputTouchConfig{
		id:         replyID,
		multiline:  true,
		readOnly:   a.busy,
		padLeftDp:  8,
		padRightDp: 4,
		padTopDp:   7,
		fontSizeSp: bodySize,
	})

	hasDraft := strings.TrimSpace(a.draft) != "" || len(a.pendingImages) > 0

	// Grounded Tablet Composer Card (unified surface: images + editor + bottom action strip).
	if wide {
		dock := el.Div().NoShrink().Bg(ui.canvas).Px(padX).Pt(8).Pb(16)
		imgStripSlot := el.Div().Px(4).Pt(2).Hidden(len(a.pendingImages) == 0)
		if strip := a.renderPendingImagesStrip(cx); strip != nil {
			imgStripSlot.Child(strip)
		}

		attachIconColor := ui.muted
		attachBg := ui.subtle
		attachText := "图片"
		if len(a.pendingImages) > 0 {
			attachIconColor = ui.accentInk
			attachBg = ui.accentSoft
			attachText = fmt.Sprintf("图片 %d/%d", len(a.pendingImages), maxPendingImages)
		}
		attachBtn := row().Name("添加图片").Gap(5).H(el.Dp(32)).Px(10).Rounded(9).NoShrink().
			Bg(attachBg).
			Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
			Child(
				assets.Lucide(cx, "paperclip", 14, attachIconColor),
				el.Text(attachText).TextSize(captionSize).Medium().TextColor(attachIconColor),
			)
		a.attachReliableTap(cx, "attach-"+a.run.ID, attachBtn, a.busy, a.pickImages)

		accessIcon, accessColor, accessBg := "shield-check", ui.muted, ui.subtle
		if a.run.Sandbox == "read-only" {
			accessIcon = "lock"
		} else if a.run.Sandbox == "full" {
			accessIcon, accessColor, accessBg = "shield-alert", ui.warning, ui.warningSoft
		}
		accessBtn := row().Name("会话权限").Gap(5).H(el.Dp(32)).Px(10).Rounded(9).NoShrink().
			Bg(accessBg).
			Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
			Child(
				assets.Lucide(cx, accessIcon, 14, accessColor),
				el.Text(runSandboxLabel(a.run.Sandbox)).TextSize(captionSize).Medium().TextColor(accessColor),
			)
		a.attachReliableTap(cx, "access-"+a.run.ID, accessBtn, a.busy, func() { a.openRunAccess(a.run) })

		modelTag := row().Gap(5).Px(8).H(el.Dp(28)).Rounded(8).Bg(ui.canvas).Child(
			assets.Lucide(cx, "sparkles", 12, ui.faint),
			el.Text(a.replyHint()).TextSize(microSize).TextColor(ui.muted).MaxLines(1),
		)

		var action *el.DivEl
		if a.run.Status == "running" && !hasDraft {
			action = row().Name("中断").Gap(6).H(el.Dp(34)).Px(14).Rounded(10).NoShrink().
				Bg(ui.dangerSoft).Border(1, ui.dangerBorder).
				Active(func(s *el.Style) { s.Bg(ui.dangerBorder) }).
				Child(
					el.Div().W(el.Dp(10)).H(el.Dp(10)).Rounded(2).Bg(ui.danger),
					el.Text("中断").TextSize(captionSize).Bold().TextColor(ui.danger),
				)
			a.attachReliableTap(cx, "stop-"+a.run.ID, action, a.busy, func() { a.confirmStop = true })
		} else {
			enabled := hasDraft && !a.busy
			sendBg, sendFg := ui.accent, ui.onAccent
			if !enabled {
				sendBg, sendFg = ui.subtle, ui.faint
			}
			action = row().Name(sendLabel).Gap(5).H(el.Dp(34)).Px(14).Rounded(10).NoShrink().
				Bg(sendBg).
				Active(func(s *el.Style) { s.Bg(ui.accentHover) }).
				Child(
					assets.Lucide(cx, "arrow-up", 15, sendFg),
					el.Text(sendLabel).TextSize(captionSize).Bold().TextColor(sendFg),
				)
			a.attachTap(cx, "send-"+a.run.ID, action, !enabled, a.send, replyID)
		}

		composerCard := el.Div().Rounded(16).Bg(ui.surface).Border(1, ui.border).Shadow(theme.ElevationSm).
			Px(12).Pt(8).Pb(10).Gap(6).Child(
			imgStripSlot,
			el.Div().Row().WFull().Child(a.replyGrowth.wrap(cx, replyID, input)),
			row().Gap(8).Pt(2).Child(attachBtn, accessBtn, modelTag, el.Div().Grow(), action),
		)
		dock.Child(composerCard)
		root.Child(dock)
		return
	}

	dock := el.Div().NoShrink().Bg(ui.canvas).Px(12).Pt(6).Pb(12).Gap(8)
	// Permanent sibling slot above the input capsule so adding/removing image
	// thumbnails never shifts Keel's state key on the focused reply TextArea.
	imgStripSlot := el.Div().Px(4).Pt(2).Hidden(len(a.pendingImages) == 0)
	if strip := a.renderPendingImagesStrip(cx); strip != nil {
		imgStripSlot.Child(strip)
	}
	dock.Child(imgStripSlot)

	capsule := row().Grow().W(el.Dp(0)).Gap(4).Pl(6).Pr(6).Py(5).Rounded(24).
		Bg(ui.surface).Border(1, ui.border).Shadow(theme.ElevationSm).Items(el.End)

	attachIconColor := ui.muted
	attachBg := transparent()
	if len(a.pendingImages) > 0 {
		attachIconColor = ui.accentInk
		attachBg = ui.accentSoft
	}
	attachBtn := el.Div().W(el.Dp(36)).H(el.Dp(36)).NoShrink().Rounded(18).Center().
		Bg(attachBg).Name("添加图片").
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		Child(assets.Lucide(cx, "paperclip", 18, attachIconColor))
	a.attachReliableTap(cx, "attach-"+a.run.ID, attachBtn, a.busy, a.pickImages)

	accessIcon, accessColor, accessBg := "shield-check", ui.muted, transparent()
	if a.run.Sandbox == "read-only" {
		accessIcon = "lock"
	} else if a.run.Sandbox == "full" {
		accessIcon, accessColor, accessBg = "shield-alert", ui.warning, ui.warningSoft
	}
	accessBtn := el.Div().W(el.Dp(36)).H(el.Dp(36)).NoShrink().Rounded(18).Center().
		Bg(accessBg).Name("会话权限").
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		Child(assets.Lucide(cx, accessIcon, 17, accessColor))
	a.attachReliableTap(cx, "access-"+a.run.ID, accessBtn, a.busy, func() { a.openRunAccess(a.run) })

	capsule.Child(a.replyGrowth.wrap(cx, replyID, input))

	action := el.Div().W(el.Dp(36)).H(el.Dp(36)).NoShrink().Rounded(18).Center()
	if a.run.Status == "running" && !hasDraft {
		action.Name("中断").Bg(ui.dangerSoft).
			Active(func(s *el.Style) { s.Bg(ui.dangerBorder) }).
			Child(el.Div().W(el.Dp(12)).H(el.Dp(12)).Rounded(3).Bg(ui.danger))
		a.attachReliableTap(cx, "stop-"+a.run.ID, action, a.busy, func() { a.confirmStop = true })
	} else {
		enabled := hasDraft && !a.busy
		sendBg, sendFg := ui.accent, ui.onAccent
		if !enabled {
			sendBg, sendFg = ui.subtle, ui.faint
		}
		action.Name(sendLabel).Bg(sendBg).
			Active(func(s *el.Style) { s.Bg(ui.accentHover) }).
			Child(assets.Lucide(cx, "arrow-up", 18, sendFg))
		a.attachTap(cx, "send-"+a.run.ID, action, !enabled, a.send, replyID)
	}
	capsule.Child(action)

	dock.Child(row().Gap(4).Items(el.End).Child(attachBtn.Mb(6), accessBtn.Mb(6), capsule))
	root.Child(dock)
}
