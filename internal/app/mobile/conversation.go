package mobile

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/maphash"
	"image"
	"image/color"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	_ "github.com/dyike/keel/ui/highlight"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/app/toolstatus"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type toolResultEntry struct {
	key            string
	text           string
	at             time.Time
	failed         bool
	commandFailure *agentrun.CommandFailure
}

type stepChecklistItem struct {
	Title  string
	Status string // "done", "in_progress", "pending", "skipped", "failed"
}

type messageStreamTrack struct {
	runID        string
	status       string
	errMsg       string
	eventsOffset int
	eventCount   int
	queuedCount  int
	lastStreamID string
	lastKind     agentrun.EventKind
	lastMsgKey   string
}

type message struct {
	key, label, body, permission string
	teamRunID                    string
	kind                         agentrun.EventKind
	streamID                     string
	at                           time.Time
	failed                       bool
	commandFailure               *agentrun.CommandFailure
	settled                      bool
	editPreview                  bool
	activeProcess                bool
	toolVisibleUntil             time.Time
	queueID                      string
	canSteer                     bool
	permTitle, permDesc, permCmd string
	question                     *questionDraft
	permNote                     string
	assistant, streaming         bool
	read                         bool
	sig                          uint64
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
	// Fast-reject 99%+ of tool calls (run_command, read_file, edit_file, etc.)
	// without allocating or running json.Unmarshal.
	if !strings.Contains(body, `"steps"`) &&
		!strings.Contains(body, `"todos"`) &&
		!strings.Contains(body, `"plan"`) &&
		!strings.Contains(body, `"entries"`) {
		return nil, false
	}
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
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "- [") {
		return nil, false
	}
	lines := strings.Split(trimmed, "\n")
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
	out := make([]message, 0, len(r.Events)/2+4)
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
	// earlier turn's resolution. Allocate maps lazily only when such events exist.
	var answeredAt map[string]int
	var resolvedAt map[string]int
	for i, e := range r.Events {
		if e.Kind == agentrun.KindUserInputResolved && e.UserInput != nil {
			if answeredAt == nil {
				answeredAt = map[string]int{}
			}
			answeredAt[e.UserInput.ID] = i
		}
		if e.Kind == agentrun.KindPermissionResolved && e.Permission != nil {
			if resolvedAt == nil {
				resolvedAt = map[string]int{}
			}
			resolvedAt[e.Permission.ID] = i
		}
	}

	// Track tool calls inside the active process group so ToolResult events
	// pair directly onto their ToolUse call, matching desktop conversation.go.
	type toolRef struct {
		groupIdx int
		toolIdx  int
	}
	var callsByStream map[string]toolRef
	var legacyQueue []toolRef
	var stepCallStream map[string]bool
	pendingLegacyStepResult := false
	var stepOwnerByScope map[string]int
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
			key:            strconv.Itoa(i + r.EventsOffset),
			kind:           e.Kind,
			body:           e.Text,
			streamID:       e.StreamID,
			at:             e.At,
			failed:         e.Failed,
			commandFailure: e.CommandFailure,
			attachments:    e.Attachments,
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
			m.streaming = r.Status == "running" && e.Phase != "" && e.Phase != agentrun.StreamEnd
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
			m.streaming = r.Status == "running" && e.Phase != "" && e.Phase != agentrun.StreamEnd
			m.settled = e.Phase == "" || e.Phase == agentrun.StreamEnd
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

		// Even a silent result completes its call. Dropping it here also
		// shifts all subsequent results in older transcripts without IDs.
		if e.Kind != agentrun.KindToolResult && strings.TrimSpace(m.body) == "" && len(m.attachments) == 0 {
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
			if stepOwnerByScope == nil {
				stepOwnerByScope = map[string]int{}
			}
			stepOwnerByScope[scope] = gIdx
			if e.Kind == agentrun.KindToolUse {
				if e.StreamID != "" {
					if stepCallStream == nil {
						stepCallStream = map[string]bool{}
					}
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
					key:            m.key,
					text:           m.body,
					at:             m.at,
					failed:         m.failed,
					commandFailure: m.commandFailure,
				})
				target.settled = e.Phase == "" || e.Phase == agentrun.StreamEnd
				target.failed = target.failed || m.failed
				continue
			}
			if !m.failed && strings.TrimSpace(m.body) == "" {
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
					if callsByStream == nil {
						callsByStream = map[string]toolRef{}
					}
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
	} else if r.Status != "running" && r.Result != nil {
		// The workflow trims the summary. Preserve whitespace in the streamed reply.
		if final := strings.TrimSpace(r.Result.FinalMessage); final != "" && final != strings.TrimSpace(last) {
			out = append(out, message{key: "result", label: agent, assistant: true, body: r.Result.FinalMessage})
		}
	}
	if r.Error != "" {
		out = append(out, message{key: "error", label: "错误", body: r.Error})
	}
	for idx, q := range r.Queued {
		qKey := q.ID
		if qKey == "" {
			qKey = strconv.Itoa(idx)
		}
		out = append(out, message{key: "queue-" + qKey, queueID: q.ID, canSteer: q.CanSteer && r.Status == "running", label: "待发送", body: q.Text, attachments: q.Attachments})
	}
	// Strip any process group stubs whose steps were moved to a later group in the same turn.
	cleaned := out[:0]
	for group, m := range out {
		// ACP emits both a file preview and a tool result for an edit.
		// Keep both visible, but count the operation once in this group.
		for i := range m.tools {
			change := &m.tools[i]
			if change.kind != agentrun.KindFileChange {
				continue
			}
			if prefix, id, ok := strings.Cut(change.streamID, "-files-"); ok && id != "" {
				if ref, found := callsByStream[prefix+"-tool-"+id]; found && ref.groupIdx == group {
					change.editPreview = !change.failed || m.tools[ref.toolIdx].failed
				}
			}
		}
		if strings.HasPrefix(m.key, "tools-") && !isProcessGroup(m) {
			continue
		}
		cleaned = append(cleaned, m)
	}
	// Mark each sent user message as read (Feishu-style) once the agent has
	// started running/thinking on this turn or emitted a response after it
	// (reasoning, tool call, step, reply, question, permission request, or
	// error), or once the run completed cleanly. Queued ("待发送") messages
	// always stay unread until dequeued into an active turn.
	for i := range cleaned {
		if cleaned[i].label != "我" {
			continue
		}
		responded := false
		for j := i + 1; j < len(cleaned); j++ {
			next := cleaned[j]
			if next.label == "我" || next.label == "待发送" {
				break
			}
			if next.assistant || isProcessGroup(next) || next.question != nil || next.label == "请求授权" || next.label == "错误" {
				responded = true
				break
			}
		}
		if responded || (r.Status == "running" && r.Error == "") || r.Status == "succeeded" || r.Status == "completed" {
			cleaned[i].read = true
		}
	}
	return cleaned
}

var msgSigSeed = maphash.MakeSeed()

func hashInt(h *maphash.Hash, v int) {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(v))
	h.Write(buf[:])
}

func messageSignature(m message) uint64 {
	var h maphash.Hash
	h.SetSeed(msgSigSeed)
	var flags byte
	if m.activeProcess {
		flags |= 1 << 0
	}
	if m.streaming {
		flags |= 1 << 1
	}
	if m.read {
		flags |= 1 << 2
	}
	if m.canSteer {
		flags |= 1 << 3
	}
	h.WriteByte(flags)
	h.WriteString(m.label)
	h.WriteByte(0)
	h.WriteString(m.body)
	h.WriteByte(0)
	hashInt(&h, len(m.tools))
	for _, t := range m.tools {
		h.WriteString(t.key)
		h.WriteByte(0)
		if t.kind == agentrun.KindReasoning || t.kind == agentrun.KindToolUse {
			h.WriteString(t.body)
			h.WriteByte(0)
		}
		hashInt(&h, len(t.details))
		var tf byte
		if t.settled {
			tf |= 1 << 0
		}
		if t.failed {
			tf |= 1 << 1
		}
		h.WriteByte(tf)
	}
	hashInt(&h, len(m.steps))
	for _, s := range m.steps {
		h.WriteString(s.Status)
		h.WriteByte(0)
		h.WriteString(s.Title)
		h.WriteByte(0)
	}
	return h.Sum64()
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *client) tryFastUpdateStreamingTail() bool {
	n := len(a.run.Events)
	if n == 0 || len(a.messages) == 0 || a.run.Error != "" {
		return false
	}
	tr := a.streamTrack
	if tr.runID == "" ||
		tr.runID != a.run.ID ||
		tr.status != a.run.Status ||
		tr.errMsg != a.run.Error ||
		tr.eventsOffset != a.run.EventsOffset ||
		tr.eventCount != n ||
		tr.queuedCount != len(a.run.Queued) ||
		tr.lastKind != agentrun.KindMessage {
		return false
	}
	lastEv := a.run.Events[n-1]
	if lastEv.Kind != agentrun.KindMessage || lastEv.StreamID != tr.lastStreamID {
		return false
	}
	if strings.TrimSpace(lastEv.Text) == "" {
		return false
	}
	m := &a.messages[len(a.messages)-1]
	if !m.assistant || m.key != tr.lastMsgKey {
		return false
	}
	nextStreaming := a.run.Status == "running" && lastEv.Phase != "" && lastEv.Phase != agentrun.StreamEnd
	if m.body == lastEv.Text && m.streaming == nextStreaming {
		return true
	}
	m.body = lastEv.Text
	m.streaming = nextStreaming
	if d := m.doc; d != nil && d.Source() != m.body {
		if rest, ok := strings.CutPrefix(m.body, d.Source()); ok {
			d.Append(rest)
		} else {
			d.SetSource(m.body)
		}
	}
	sig := messageSignature(*m)
	if sig != m.sig {
		m.sig = sig
		if a.scroll != nil {
			a.scroll.Invalidate(m.key)
		}
	}
	return true
}

func (a *client) setMessages() {
	if a.tryFastUpdateStreamingTail() {
		return
	}
	// Reuse documents across snapshots, including when prepending older history.
	docs := make(map[string]*markdown.Doc, len(a.messages))
	var previousActive string
	var drafts map[string]*questionDraft
	prevSigs := make(map[string]uint64, len(a.messages))
	for _, m := range a.messages {
		if m.activeProcess {
			previousActive = m.key
		}
		if d := m.question; d != nil && d.runID == a.run.ID {
			if drafts == nil {
				drafts = map[string]*questionDraft{}
			}
			drafts[d.request.ID] = d
		}
		sig := m.sig
		if sig == 0 {
			sig = messageSignature(m)
		}
		prevSigs[m.key] = sig
		if m.doc != nil {
			docs[m.key] = m.doc
		}
		for _, t := range m.tools {
			if t.doc != nil {
				docs[t.key] = t.doc
			}
		}
	}
	built := transcript(a.run)
	trackToolActivity(a.messages, built)
	a.messages = make([]message, 0, len(built))
	keys := make([]string, 0, len(built))
	var changed []string
	for _, m := range built {
		if d := m.question; d != nil && drafts != nil {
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
		m.sig = messageSignature(m)
		if prev, existed := prevSigs[m.key]; existed && prev != m.sig {
			changed = append(changed, m.key)
		}
		a.messages = append(a.messages, m)
		keys = append(keys, m.key)
	}
	// Clear only the override made while working, even for offscreen rows.
	if previousActive != "" {
		delete(a.expanded, previousActive)
	}
	if !sameStringSlice(a.messageKeys, keys) {
		a.messageKeys = keys
		a.scroll.SetKeys(keys)
	}
	if len(changed) > 0 {
		a.scroll.Invalidate(changed...)
	}
	// Record trailing streaming message metadata for O(1) incremental deltas.
	a.streamTrack = messageStreamTrack{}
	if n := len(a.run.Events); n > 0 && len(a.messages) > 0 && a.run.Error == "" && a.run.Status == "running" {
		lastEv := a.run.Events[n-1]
		lastMsg := a.messages[len(a.messages)-1]
		if lastEv.Kind == agentrun.KindMessage && lastMsg.assistant && lastMsg.key == strconv.Itoa(n-1+a.run.EventsOffset) {
			a.streamTrack = messageStreamTrack{
				runID:        a.run.ID,
				status:       a.run.Status,
				errMsg:       a.run.Error,
				eventsOffset: a.run.EventsOffset,
				eventCount:   n,
				queuedCount:  len(a.run.Queued),
				lastStreamID: lastEv.StreamID,
				lastKind:     lastEv.Kind,
				lastMsgKey:   lastMsg.key,
			}
		}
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

type toolDisplayCacheKey struct {
	kind agentrun.EventKind
	body string
}

type toolDisplayCacheEntry struct {
	title, body, icon string
	activity          agentActivity
}

var toolDisplayCache = struct {
	mu    sync.RWMutex
	items map[toolDisplayCacheKey]toolDisplayCacheEntry
}{items: make(map[toolDisplayCacheKey]toolDisplayCacheEntry)}

func cachedToolDisplay(t message) toolDisplayCacheEntry {
	key := toolDisplayCacheKey{kind: t.kind, body: t.body}
	toolDisplayCache.mu.RLock()
	if entry, ok := toolDisplayCache.items[key]; ok {
		toolDisplayCache.mu.RUnlock()
		return entry
	}
	toolDisplayCache.mu.RUnlock()

	title, body, icon := computeMobileToolDisplay(t)
	act := computeToolActivity(t, body, icon)
	entry := toolDisplayCacheEntry{title: title, body: body, icon: icon, activity: act}

	toolDisplayCache.mu.Lock()
	if len(toolDisplayCache.items) >= 256 {
		clear(toolDisplayCache.items)
	}
	toolDisplayCache.items[key] = entry
	toolDisplayCache.mu.Unlock()
	return entry
}

// mobileToolDisplay mirrors desktop OneCatch's toolDisplay: parses
// "ToolName {json}" or plain JSON/command payloads into clean Chinese action
// titles, Lucide icons, and structured code sections, cached by (kind, body)
// to avoid per-frame JSON unmarshaling and regex cleaning.
func mobileToolDisplay(t message) (title, body, icon string) {
	e := cachedToolDisplay(t)
	return e.title, e.body, e.icon
}

func computeMobileToolDisplay(t message) (title, body, icon string) {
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
	// A command argument or path containing "search" or "web" is not a tool name.
	if name == "" && !strings.ContainsAny(body, " \n\t") {
		lower = strings.ToLower(body)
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
	case lower == "tool" && len(args) > 0:
		if _, ok := args["command"].(string); ok {
			action, icon = "执行命令", "square-terminal"
		} else if _, ok := args["cmd"].(string); ok {
			action, icon = "执行命令", "square-terminal"
		} else if _, ok := args["CommandLine"].(string); ok {
			action, icon = "执行命令", "square-terminal"
		} else if isPathTarget {
			action, icon = "读取文件", "book-open"
		}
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
	activity     agentActivity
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
		if t.kind == agentrun.KindFileChange && t.editPreview {
			continue
		}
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
	if s.active {
		s.activity = activeProcessActivity(m)
		if s.activity.icon == "brain-circuit" {
			s.liveThinking = true
		}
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
	case s.active && s.activity.label != "" && s.tools > 0:
		if s.liveThinking {
			return fmt.Sprintf("%s · 已运行 %d 个工具", s.activity.label, s.tools)
		}
		return fmt.Sprintf("%s · %d 个工具", s.activity.label, s.tools)
	case s.active && s.activity.label != "":
		if s.stepsTotal > 0 {
			return fmt.Sprintf("%s · %d/%d 步骤", s.activity.label, s.stepsDone, s.stepsTotal)
		}
		return s.activity.label + "…"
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

func (a *client) renderMarkdownSelectable(cx *el.Context, key string, doc *markdown.Doc, blockGap float32) el.Element {
	// Keep horizontal rules and table borders subtle, matching desktop conversation_markdown.go.
	// Touch long-press selection, teardrop handles, and floating Copy/Select All
	// are built directly into Keel's markdown.Doc.
	p := theme.Current()
	p.Border = ui.seam
	return cx.Themed(p, el.ViewFunc(func(cx *el.Context) el.Element {
		r := doc.Render(cx)
		if col, ok := r.(*el.DivEl); ok && blockGap > 0 {
			col.Gap(blockGap)
		}
		return r
	}))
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
		act := classifyToolActivity(t)
		if icon == "square-terminal" && act.icon != "" {
			icon = act.icon
		}
		running := active && isTail && (t.kind == agentrun.KindToolUse || (t.kind == agentrun.KindFileChange && t.streaming)) && !t.settled && !t.failed
		caret := "chevron-right"
		if open {
			caret = "chevron-down"
		}
		titleColor := ui.muted
		if open || running {
			titleColor = ui.ink
		}
		key := t.key
		var leading el.Element = el.Div().Size(el.Dp(22)).NoShrink().Center().Child(assets.Lucide(cx, icon, 15, ui.muted))
		if running {
			leading = el.Div().Size(el.Dp(22)).Rounded(11).Bg(ui.accentSoft).NoShrink().Center().
				Child(assets.Lucide(cx, act.icon, 12, ui.accentInk))
		}
		headRow := row().Name(title).Gap(8).MinH(el.Dp(38)).Px(11).Py(7).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(func() { a.toggleToolRow(key) }).
			Child(
				leading,
				el.Text(title).TextSize(subSize).Medium().TextColor(titleColor).MaxLines(1).Grow().W(el.Dp(0)),
			)
		if t.failed {
			headRow.Child(assets.Lucide(cx, "triangle-alert", 13, ui.danger))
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
			showFailure := func(cmd *agentrun.CommandFailure, output string) {
				if reason := toolstatus.Failure(cmd, output); reason != "" {
					detailBox.Child(el.Text(reason).TextSize(captionSize).Medium().TextColor(ui.danger))
				}
			}
			if t.kind == agentrun.KindToolResult && t.failed {
				showFailure(t.commandFailure, t.body)
			}
			if t.kind == agentrun.KindToolUse && strings.HasSuffix(title, "参数未保存") {
				detailBox.Child(el.Text("这条记录未保存工具参数").TextSize(captionSize).TextColor(ui.muted))
			} else {
				for si, sec := range mobileToolCodeSections(t, label, body) {
					detailBox.Child(a.renderToolCodeBlock(cx, fmt.Sprintf("%s/cmd/%d", t.key, si), sec))
				}
			}
			for ri, res := range t.details {
				if res.failed {
					showFailure(res.commandFailure, res.text)
				}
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
	trigger := row().Name(label).Gap(6).MinH(el.Dp(30)).Py(4).Px(2).NoShrink().
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if a.expanded == nil {
				a.expanded = map[string]bool{}
			}
			a.expanded[key] = !open
		})
	if sum.active {
		trigger.Child(
			el.Div().Size(el.Dp(18)).Rounded(9).Bg(ui.accentSoft).NoShrink().Center().
				Child(assets.Lucide(cx, sum.activity.icon, 11, ui.accentInk)),
		)
	}
	labelClr := ui.muted
	if sum.active {
		labelClr = ui.ink
	}
	trigger.Child(el.Text(label).TextSize(subSize).TextColor(labelClr).MaxLines(1))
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
		errors := toolstatus.ErrorCount(sum.failed)
		trigger.Name(label+" · "+errors).Child(
			el.Text("·").TextSize(captionSize).TextColor(ui.faint),
			el.Text(errors).TextSize(captionSize).TextColor(ui.muted).MaxLines(1),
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
					prose.Child(el.Text(txt).ID("reasoning-" + m.tools[i].key).Selectable().TextSize(subSize).LineHeight(1.55).TextColor(ui.muted))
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
			if scroller := a.activeScroller(); scroller != nil {
				scroller.Invalidate(key)
				scroller.ScrollToMessage(key)
			}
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
			wrap.Pt(tabletHeaderHeight - 6)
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
	return a.messageRowFrom(cx, a.messages, i)
}

func (a *client) messageRowFrom(cx *el.Context, msgs []message, i int) el.Element {
	m := &msgs[i]
	if m.key == "earlier" {
		return secondaryButton("加载更早的消息", func() { a.read(true) })
	}
	if isProcessGroup(*m) {
		elRow := a.renderProcessGroup(cx, m)
		if i > 0 && msgs[i-1].label == "我" {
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
				doc.SetStreaming(m.streaming && si == len(segs)-1)
				body.Child(a.renderMarkdownSelectable(cx, segKey, doc, 14))
			}
		} else {
			if m.doc == nil {
				m.doc = a.document(m.body)
			}
			m.doc.SetStreaming(m.streaming)
			body = el.Div().WFull().Px(2).Child(a.renderMarkdownSelectable(cx, m.key, m.doc, 14))
		}
		if i > 0 && msgs[i-1].label == "我" {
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
		bubblePl := float32(36)
		if w, _ := a.usableSize(cx); a.usesWorkspaceShell(w) {
			readW := min(conversationReadingMaxW, a.detailPaneWidth(cx)-48)
			bubblePl = max(float32(56), min(float32(180), readW*0.24))
		}
		wrap := el.Div().Pl(bubblePl).Items(el.End)
		if i > 0 && msgs[i-1].label != "我" {
			wrap.Pt(10)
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
				el.Text(shown).ID("msg-"+key).Selectable().SelectionColors(ui.bubbleSelBg, ui.bubbleHandle).
					MaxLines(maxLines).TextSize(bodySize).TextColor(ui.bubbleInk).LineHeight(1.48),
			)
			if long {
				bubble.Child(a.sentToggle(cx, key, expanded))
			}
		}
		// Feishu-style circular read/unread receipt anchored to the bottom-left of the bubble.
		receipt := msgReceiptIndicator(cx, m.read)
		bubbleRow := el.Div().Row().Items(el.End).Justify(el.End).Gap(6).Child(receipt, bubble)
		return wrap.Child(bubbleRow)

	case "待发送":
		key := m.key
		queueID := m.queueID
		bodyText := cleanDisplayText(m.body)
		attGrid := a.renderMessageAttachments(cx, m.attachments, false)
		w, _ := a.usableSize(cx)
		wide := a.usesWorkspaceShell(w)
		bubblePl := float32(36)
		if wide {
			readW := min(conversationReadingMaxW, a.detailPaneWidth(cx)-48)
			bubblePl = max(float32(56), min(float32(180), readW*0.24))
		}
		selected := queueID != "" && a.queuedMenuID == queueID
		borderClr := ui.accentBorder
		borderW := float32(1)
		shadow := theme.ElevationSm
		if selected {
			borderClr = ui.accent
			borderW = 1.5
			shadow = theme.ElevationMd
		}
		toggleMenu := func() {
			if a.queuedBusy() || queueID == "" {
				return
			}
			if a.queuedMenuID == queueID {
				a.queuedMenuID = ""
			} else {
				a.queuedMenuID = queueID
			}
		}
		anchorID := ""
		if queueID != "" {
			anchorID = "queued-bubble-" + queueID
		}
		bubble := el.Div().Px(16).Py(11).Gap(8).
			RoundedCorners(18, 6, 18, 18).
			Bg(ui.accentSoft).Border(borderW, borderClr).Shadow(shadow)
		if anchorID != "" {
			bubble.ID(anchorID)
		}
		if attGrid != nil {
			bubble.Child(attGrid)
		}
		if bodyText != "" {
			label := el.Text(bodyText).ID("msg-" + key).TextSize(bodySize).TextColor(ui.ink).LineHeight(1.48)
			if queueID == "" {
				label.Selectable()
			}
			bubble.Child(label)
		}
		if queueID != "" {
			bubble.Active(func(s *el.Style) { s.BorderColor(ui.accent) }).OnClick(toggleMenu)
		}
		// Unread Feishu hollow circle anchored at the bottom-left of the queued bubble.
		// Tapping either the bubble or the unread circle opens the floating Feishu capsule.
		receipt := msgReceiptIndicator(cx, false)
		if queueID != "" {
			if rDiv, ok := receipt.(*el.DivEl); ok {
				rDiv.OnClick(toggleMenu)
			}
		}
		bubbleRow := el.Div().Row().Items(el.End).Justify(el.End).Gap(6).Child(receipt, bubble)

		if selected && anchorID != "" {
			capsuleTint := ui.surface
			capsuleTint.A = 240
			if ui.dark {
				capsuleTint.A = 244
			}
			type capsuleAction struct {
				name, icon, label string
				fg                color.NRGBA
				onClick           func()
			}
			var items []capsuleAction
			if m.canSteer {
				items = append(items, capsuleAction{
					name:  "插队发送",
					icon:  "corner-down-right",
					label: "插队发送",
					fg:    ui.accentInk,
					onClick: func() {
						a.closeQueuedMenu()
						if !a.queuedBusy() {
							a.steerQueued(queueID)
						}
					},
				})
			}
			items = append(items, capsuleAction{
				name:  "编辑待发送消息",
				icon:  "square-pen",
				label: "编辑",
				fg:    ui.ink,
				onClick: func() {
					a.closeQueuedMenu()
					if !a.queuedBusy() {
						a.openQueuedEdit(queueID, m.body)
					}
				},
			})
			if bodyText != "" {
				items = append(items, capsuleAction{
					name:  "复制待发送消息",
					icon:  "copy",
					label: "复制",
					fg:    ui.ink,
					onClick: func() {
						el.WriteClipboard(m.body)
						a.closeQueuedMenu()
						a.showToast("已复制")
					},
				})
			}
			items = append(items, capsuleAction{
				name:  "撤回待发送消息",
				icon:  "rotate-ccw",
				label: "撤回",
				fg:    ui.danger,
				onClick: func() {
					a.closeQueuedMenu()
					if !a.queuedBusy() {
						a.confirmRecallID = queueID
						a.confirmRecallText = m.body
						a.confirmRecallTaskID = a.queuedTeamTask()
					}
				},
			})
			capsule := el.Div().Row().Items(el.Center).Px(4).Py(4).Rounded(18).
				Bg(ui.surface).Border(1, ui.border).Shadow(theme.ElevationLg).
				Glass().GlassTint(capsuleTint).GlassClarity(0.72).GlassSpecular(-0.35, -0.9)
			for idx, it := range items {
				it := it
				if idx > 0 {
					capsule.Child(el.Div().W(el.Dp(1)).H(el.Dp(16)).Bg(ui.seam))
				}
				capsule.Child(
					row().Name(it.name).Gap(4).H(el.Dp(34)).Px(10).Rounded(14).NoShrink().
						Active(func(s *el.Style) { s.Bg(ui.subtle) }).
						OnClick(it.onClick).
						Child(
							assets.Lucide(cx, it.icon, 13, it.fg),
							el.Text(it.label).TextSize(captionSize).Medium().TextColor(it.fg).MaxLines(1),
						),
				)
			}
			topInset := float32(conversationHeaderHeight + 8)
			if wide {
				topInset = tabletHeaderHeight + 8
			}
			cx.Overlay("queued-menu-"+queueID,
				el.Anchored(anchorID, capsule).
					Placement(el.Top, el.End).
					TopInset(topInset).
					Offset(8).
					OnDismiss(a.closeQueuedMenu),
			)
		}

		wrap := el.Div().Pl(bubblePl).Items(el.End).Child(bubbleRow)
		if i > 0 && msgs[i-1].label != "待发送" {
			wrap.Pt(8)
		}
		return wrap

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
			approval.Child(el.Text(m.permDesc).ID("perm-desc-" + m.key).Selectable().TextSize(subSize).TextColor(ui.muted).LineHeight(1.45))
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
		runID, permID := m.teamRunID, m.permission
		canRespond := !a.stale && !a.busy
		if runID != "" {
			canRespond = !a.team.busy && a.team.session.taskID == runID
		}
		if permID != "" && canRespond {
			respond := func(decision string) {
				if runID != "" {
					a.respondTeamPerm(runID, permID, decision)
					return
				}
				a.control(permID, decision)
			}
			approval.Child(
				row().Gap(10).Pt(2).Child(
					secondaryButton("拒绝", func() { respond("deny") }).Grow().W(el.Dp(0)),
					primaryButton("允许一次", func() { respond("allow_once") }, false).MinH(el.Dp(44)).Grow().W(el.Dp(0)),
				),
			)
		}
		return approval

	case "错误":
		key := m.key
		errText := cleanDisplayText(m.body)
		return el.Div().Rounded(14).Bg(ui.dangerSoft).Border(1, ui.dangerBorder).P(14).Gap(8).Child(
			row().Gap(6).Child(
				assets.Lucide(cx, "triangle-alert", 15, ui.danger),
				el.Text("运行出错").Bold().TextSize(subSize).TextColor(ui.danger),
			),
			el.Text(errText).ID("msg-"+key).Selectable().TextSize(subSize).TextColor(ui.ink).LineHeight(1.45),
		)
	}

	return el.Div().Rounded(14).Bg(ui.surface).Border(1, ui.seam).P(14).Gap(6).Child(
		el.Text(m.label).TextSize(captionSize).TextColor(ui.muted).Bold(),
		el.Text(cleanDisplayText(m.body)).ID("msg-"+m.key).Selectable().TextSize(bodySize).TextColor(ui.ink).LineHeight(1.45),
	)
}

// msgReceiptIndicator renders a Feishu-style circular read/unread badge to the
// bottom-left of a right-aligned user bubble: green ring-check when the agent
// has started responding (已读), muted hollow ring when still pending (未读).
func msgReceiptIndicator(cx *el.Context, read bool) el.Element {
	icon, clr, label := "msg-unread", ui.faint, "未读"
	if read {
		icon, clr, label = "msg-read", ui.success, "已读"
	}
	return el.Div().Name(label).W(el.Dp(16)).H(el.Dp(20)).Pb(4).NoShrink().Center().
		Child(assets.Lucide(cx, icon, 15, clr))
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
	wide   bool
	target float32
	height el.AnimatedFloat

	open, ready, stop, images, typing el.AnimatedFloat
}

// Animate the viewport only. The editor keeps its natural AutoGrow height
// so wrapping, caret placement and IME state stay independent of the tween.
func (g *replyGrowth) wrap(cx *el.Context, input *el.InputEl) *el.DivEl {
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
	if ui.dark {
		tint := ui.surface
		tint.A = 164
		return surface.Glass().GlassTint(tint).GlassClarity(0.34).GlassSpecular(-0.4, -0.9).
			Active(func(s *el.Style) { s.GlassBoost(0.35) })
	}
	// Light mode: keep the tint crystal-clear with a whisper-delicate edge and
	// airy lift so white glass doesn't wash out against a light canvas.
	tint := color.NRGBA{R: 255, G: 255, B: 255, A: 92}
	rim := color.NRGBA{R: 15, G: 23, B: 42, A: 18}
	return surface.Glass().GlassTint(tint).GlassClarity(0.24).GlassSpecular(-0.4, -0.9).
		Border(1, rim).Shadow(theme.ElevationSm).
		Active(func(s *el.Style) { s.GlassBoost(0.35) })
}

func (a *client) conversationHeader(cx *el.Context) el.Element {
	openStatus := func() {
		if !a.busy {
			a.openRunMenu(a.run, true)
			a.runMenu.mode = runMenuStatus
		}
	}
	openActions := func() {
		if !a.busy {
			a.openRunMenu(a.run, true)
		}
	}
	status, fg, _ := statusMeta(a.run.Status)
	liveAct, liveActive := conversationActiveActivity(a.run.Status, a.run.Error, a.messages)
	if liveAct.label != "" {
		status = liveAct.label
	}
	width, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(width)

	if wide {
		dw := a.detailPaneWidth(cx)
		subText := "· " + agentName(string(a.run.Runtime)) + " · " + a.projectName(a.run.WorkspaceID)
		branch := strings.TrimSpace(a.run.Branch)
		if branch == "" && a.run.Worktree != nil {
			branch = strings.TrimSpace(a.run.Worktree.Branch)
		}
		if branch != "" && dw >= 580 {
			subText += " · " + branch
		}
		meta := row().Gap(5).Child(
			el.Div().W(el.Dp(6)).H(el.Dp(6)).NoShrink().Rounded(3).Bg(fg),
			el.Text(status).Medium().TextSize(microSize).TextColor(fg).NoShrink(),
			el.Text(subText).MaxLines(1).TextSize(microSize).TextColor(ui.muted).Grow().W(el.Dp(0)),
		)
		glassCircle := func(iconName, label string, click func()) el.Element {
			return conversationGlass(el.Div().Size(el.Dp(44)).Rounded(22).NoShrink().Center()).
				Name(label).OnClick(click).Child(tabletIcon(cx, iconName, 22, ui.ink))
		}
		toggleIcon, toggleLabel := "panel-left-open", "展开会话列表"
		if a.sidebarVisible(width) {
			toggleIcon, toggleLabel = "panel-left-close", "收起会话列表"
		}
		toggleBtn := glassCircle(toggleIcon, toggleLabel, func() {
			if a.isOverlaySidebar(width) {
				cx.Focus("")
			}
			a.toggleSidebar(width)
		})
		textCol := el.Div().Grow().W(el.Dp(0)).Gap(1).Justify(el.Center).Child(
			el.Text(title(a.run)).Weight(font.SemiBold).MaxLines(1).TextSize(subSize+1).TextColor(ui.ink),
			meta,
		)
		titleCol := conversationGlass(row().Grow().W(el.Dp(0)).H(el.Dp(44)).Gap(8).Rounded(22).Pl(15).Pr(15)).
			Name("会话详情").OnClick(openStatus).Child(textCol)
		if liveActive {
			titleCol.Pr(8).Child(titleActivityGlyph(cx, liveAct))
		}
		right := row().Gap(8).NoShrink()
		if usage := usageForSession(a.run); !a.stale && !a.confirmStop && usage.total > 0 {
			right.Child(a.tabletSessionStatusChip(cx, usage, dw < 520))
		}
		right.Child(glassCircle("ellipsis", "会话操作", openActions))
		return row().Gap(8).Px(14).H(el.Dp(tabletHeaderHeight)).NoShrink().Child(toggleBtn, titleCol, right)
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
	textCol := el.Div().Grow().W(el.Dp(0)).Gap(1).Justify(el.Center).Child(
		el.Text(title(a.run)).Medium().MaxLines(1).TextSize(subSize+1).TextColor(ui.ink),
		meta,
	)
	titleCol := conversationGlass(row().Grow().W(el.Dp(0)).H(el.Dp(44)).Gap(8).Rounded(22).Pl(14).Pr(14)).
		Name("会话详情").OnClick(openStatus).Child(textCol)
	if liveActive {
		titleCol.Pr(8).Child(titleActivityGlyph(cx, liveAct))
	}
	bar.Child(
		button("chevron-left", "返回", a.back),
		titleCol,
		button("ellipsis", "会话操作", openActions),
	)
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
	if a.opening {
		root.Child(bar)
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
	scrollArea := el.Div().Grow().H(el.Dp(0)).Child(el.Div().WFull().HFull().Child(a.scroll.Render(cx)))
	if barDiv, ok := bar.(*el.DivEl); ok {
		scrollArea.Child(barDiv.Absolute().Top(0).Left(0).Right(0))
	}
	if showFloatingUsage {
		scrollArea.Child(a.sessionStatusBar(cx, usage))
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
	root.Child(a.replyDock(cx, wide, padX))
}
