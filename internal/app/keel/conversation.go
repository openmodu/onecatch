package keeldesktop

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	_ "github.com/dyike/keel/ui/highlight"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/app/toolstatus"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"golang.org/x/image/math/fixed"
)

type conversationState struct {
	toolCopies   copyActions
	lanes        map[string]*conversationLane
	pages        map[string]int
	renderedRows map[string]bool
	selection    markdown.SelectionGroup
	open         map[string]bool
	overridden   map[string]bool
	wasActive    map[string]bool
	views        map[string]*conversationDocView
	toolDocs     map[string]*markdown.Doc
	// toolDocContent is the content each tool document was last synced to.
	toolDocContent  map[string]toolCodeContent
	tools           map[string]*toolMemo
	copies          entryCopies
	toolResults     map[string]*toolResultView
	fileChanges     map[string]*fileChangeView
	images          map[string]*kit.ImageView
	imagePreviews   map[string]*attachmentImagePreview
	markdownImages  map[string]*conversationMarkdownImages
	markdownPreview *attachmentImagePreview
	copyButtons     map[string]*kit.CopyButtonView
	messages        map[string]*kit.MessageView
}

// entryCopies reuses the conversation's copies of transcript records between
// rebuilds. Every live frame rebuilds the whole list; allocating a fresh copy
// of each record made each frame's garbage grow with the run's history. A
// record replaced in the transcript gets a new copy; the others keep theirs.
type entryCopies struct {
	copies, groups map[*entry]*entry
	next, nextG    map[*entry]*entry
}

func (c *entryCopies) record(original *entry) *entry {
	if c == nil {
		e := *original
		e.details = nil
		return &e
	}
	e := c.copies[original]
	if e == nil {
		e = new(entry)
	}
	details := e.details
	clear(details)
	*e = *original
	e.details = details[:0]
	e.steps = nil
	e.stepsEndAt = time.Time{}
	c.next[original] = e
	return e
}

func (c *entryCopies) group(first *entry) *entry {
	if c == nil {
		return &entry{key: "process/" + first.key, step: first.step, at: first.at, process: []*entry{first}}
	}
	// A copy always stands for the same transcript record, so a group
	// found by its first copy keeps the same key.
	g := c.groups[first]
	if g == nil {
		g = &entry{key: "process/" + first.key}
	}
	process := g.process
	clear(process)
	*g = entry{key: g.key, step: first.step, at: first.at, process: append(process[:0], first)}
	c.nextG[first] = g
	return g
}

func (c *entryCopies) groupSteps(first *entry, steps []stepChecklistItem) *entry {
	if c == nil {
		return &entry{key: "process/" + first.key, step: first.step, at: first.at, steps: steps, stepsEndAt: first.at}
	}
	g := c.groups[first]
	if g == nil {
		g = &entry{key: "process/" + first.key}
	}
	process := g.process
	clear(process)
	*g = entry{key: g.key, step: first.step, at: first.at, process: process[:0], steps: steps, stepsEndAt: first.at}
	c.nextG[first] = g
	return g
}

func (c *entryCopies) begin() {
	if c == nil {
		return
	}
	if c.next == nil {
		c.next, c.nextG = map[*entry]*entry{}, map[*entry]*entry{}
	}
	clear(c.next)
	clear(c.nextG)
}

func (c *entryCopies) finish() {
	if c != nil {
		c.copies, c.next = c.next, c.copies
		c.groups, c.nextG = c.nextG, c.groups
	}
}

type toolCallKey struct{ step, stream string }

// Pair tool returns before grouping adjacent process records. A call ID is
// local to its step; parallel calls must never steal each other's results.
func buildConversationEntries(raw []*entry) []*entry {
	return buildConversationEntriesWith(raw, nil)
}

func buildConversationEntriesWith(raw []*entry, copies *entryCopies) []*entry {
	copies.begin()
	defer copies.finish()
	items := make([]*entry, 0, len(raw))
	calls := map[toolCallKey]*entry{}
	legacy := map[string][]*entry{}
	ambiguous := map[string]bool{}
	queues := map[string]*entry{}
	for _, original := range raw {
		e := copies.record(original)
		if e.kind == agentrun.KindQueueStatus {
			// Queue notifications are snapshots, not tool calls. Keep one row
			// per step run at its original position while its status updates.
			if previous := queues[e.step]; previous != nil {
				previous.text, previous.revision = e.text, e.revision
				previous.queueUpdatedAt = e.queueUpdatedAt
				if previous.queueUpdatedAt.IsZero() {
					previous.queueUpdatedAt = e.at
				}
				continue
			}
			e.key = "queue/" + e.step
			queues[e.step] = e
		}
		if e.kind == agentrun.KindToolResult {
			target := calls[toolCallKey{e.step, e.stream}]
			if target == nil && len(legacy[e.step]) == 1 && !ambiguous[e.step] {
				target = legacy[e.step][0]
			}
			// A parallel legacy batch has no IDs on its calls: do not guess
			// which command produced an output. Finish the batch without pairing.
			if !e.streaming && len(legacy[e.step]) > 0 && (target == nil || target.stream == "") {
				legacy[e.step] = legacy[e.step][1:]
				if len(legacy[e.step]) == 0 {
					delete(ambiguous, e.step)
				}
			}
			if target != nil {
				target.details = append(target.details, e)
				target.settled = !e.streaming
				target.failed = target.failed || e.failed
				if e.stream != "" {
					calls[toolCallKey{e.step, e.stream}] = target
				}
				continue
			}
		}
		if e.kind == agentrun.KindToolUse {
			if e.stream != "" {
				calls[toolCallKey{e.step, e.stream}] = e
			} else {
				legacy[e.step] = append(legacy[e.step], e)
				ambiguous[e.step] = ambiguous[e.step] || len(legacy[e.step]) > 1
			}
		} else if e.kind == agentrun.KindMessage || e.user || e.question != nil || e.permission != nil {
			delete(legacy, e.step)
			delete(ambiguous, e.step)
		}
		items = append(items, e)
	}
	out := make([]*entry, 0, len(items))
	stepOwner := map[string]*entry{}
	detachPreviousSteps := func(step string, keep *entry) {
		prev := stepOwner[step]
		if prev == nil || prev == keep {
			return
		}
		prev.steps = nil
		prev.stepsEndAt = time.Time{}
		if len(prev.process) == 0 {
			for i, candidate := range out {
				if candidate == prev {
					out = append(out[:i], out[i+1:]...)
					break
				}
			}
		}
		delete(stepOwner, step)
	}
	for _, e := range items {
		process := !e.user && e.kind != agentrun.KindMessage && e.kind != agentrun.KindError && e.kind != kindTransition && e.kind != agentrun.KindQueueStatus && e.kind != agentrun.KindFileChange
		if !process {
			out = append(out, e)
			continue
		}
		if steps, ok := parseStepChecklist(e); ok {
			var target *entry
			if len(out) > 0 && out[len(out)-1].isProcessGroup() && out[len(out)-1].step == e.step {
				target = out[len(out)-1]
				target.steps = steps
				if e.at.After(target.stepsEndAt) {
					target.stepsEndAt = e.at
				}
			} else {
				target = copies.groupSteps(e, steps)
				out = append(out, target)
			}
			// Keep at most one checklist card per step: later updates replace
			// earlier snapshots even across intervening file-change cards.
			detachPreviousSteps(e.step, target)
			stepOwner[e.step] = target
			continue
		}
		if len(out) > 0 {
			previous := out[len(out)-1]
			// Keep a step's alternating thoughts and tool calls in one
			// unified working-process timeline rather than emitting a stack
			// of separate collapsed rows before the final reply.
			if previous.isProcessGroup() && previous.step == e.step {
				previous.process = append(previous.process, e)
				continue
			}
		}
		out = append(out, copies.group(e))
	}
	return out
}

func queueStatusLabel(text string) string {
	var status struct {
		State     string  `json:"state"`
		Position  *uint32 `json:"position"`
		Operation string  `json:"operation"`
	}
	if json.Unmarshal([]byte(text), &status) != nil {
		return "等待运行"
	}
	if status.State == "ready" {
		return "排队结束"
	}
	label := "排队中"
	if status.Operation == "contextCompaction" {
		label = "上下文压缩排队中"
	}
	if status.Position != nil {
		label += fmt.Sprintf(" · 当前第 %d 位", *status.Position)
	}
	return label
}

// A folded history row keeps its first timestamp for stable placement and its
// latest timestamp for the completed wait. Never invent timing for old records.
func queueEntryLabel(e *entry) string {
	label := queueStatusLabel(e.text)
	if label == "排队结束" && !e.at.IsZero() && e.queueUpdatedAt.After(e.at) {
		seconds := int(e.queueUpdatedAt.Sub(e.at).Round(time.Second).Seconds())
		duration := fmt.Sprintf("%d秒", seconds)
		if seconds >= 60 {
			duration = fmt.Sprintf("%d分%d秒", seconds/60, seconds%60)
		}
		label += " · 等待 " + duration
	}
	return label
}

func (a *app) queueStatus(cx *el.Context, e *entry) el.Element {
	return el.Div().ID("message/"+e.key).Role("status").Row().Items(el.Center).Gap(8).Px(2).Py(8).
		Child(uiassets.Lucide(cx, "clock", 16, theme.Muted), el.Text(queueEntryLabel(e)).TextSize(13).Medium().TextColor(theme.Muted))
}

func (a *app) conversationOpen(key string, active bool) bool {
	s := &a.conversation
	if s.open == nil {
		s.open = map[string]bool{}
		s.overridden = map[string]bool{}
	}
	if !s.overridden[key] {
		return active
	}
	return s.open[key]
}

// syncProcessCollapse resets a working-process group's manual override when it
// transitions from active to settled so finished work always auto-collapses,
// while preserving explicit toggles made after the group has already settled.
func (a *app) syncProcessCollapse(key string, active bool) {
	s := &a.conversation
	if s.wasActive == nil {
		s.wasActive = map[string]bool{}
	}
	if active {
		s.wasActive[key] = true
		return
	}
	if s.wasActive[key] {
		delete(s.wasActive, key)
		delete(s.overridden, key)
		delete(s.open, key)
	}
}

func (a *app) toggleConversation(key string, active bool) {
	next := !a.conversationOpen(key, active)
	a.conversation.open[key], a.conversation.overridden[key] = next, true
	a.invalidateConversationEntry(key)
}

type processSummary struct {
	active       bool
	liveThinking bool
	tools        int
	lastTool     int
	thoughts     int
	failed       int
	stepsDone    int
	stepsTotal   int
	currentStep  string
	duration     string
}

// processDuration measures a finished working group purely from recorded event
// timestamps. Running groups omit elapsed time so idle frames never tick.
func processDuration(e *entry) string {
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
	record(e.at)
	record(e.stepsEndAt)
	for _, item := range e.process {
		record(item.at)
		for _, detail := range item.details {
			record(detail.at)
		}
	}
	if start.IsZero() || !end.After(start) {
		return ""
	}
	d := end.Sub(start)
	if d < time.Second {
		return ""
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
	}
	s := int(d.Round(time.Second).Seconds())
	return fmt.Sprintf("%dm %ds", s/60, s%60)
}

// processState summarizes what a working-process group draws in its header:
// whether it is the step's live working group, how many tools, thoughts, steps
// and failures it holds, and its finished duration.
func (a *app) processState(e *entry) processSummary {
	var s processSummary
	activeTeamStep := a.team.activeStep != "" && a.team.activeStep == e.step
	if activeTeamStep || a.detail != nil && a.detail.Active {
		for i := len(a.entries) - 1; i >= 0; i-- {
			item := a.entries[i]
			if item.step != e.step || item.kind == agentrun.KindQueueStatus {
				continue
			}
			s.active = item.key == e.key
			break
		}
		if a.detail != nil {
			for _, run := range a.detail.StepRuns {
				if run.ID == e.step && run.Status != "running" {
					s.active = false
				}
			}
		}
	}
	urgent := false
	s.lastTool = -1
	for i, item := range e.process {
		switch item.kind {
		case agentrun.KindToolUse:
			s.tools++
			s.lastTool = i
		case agentrun.KindReasoning:
			s.thoughts++
		}
		if item.failed {
			s.failed++
		}
		urgent = urgent || item.permission != nil || item.question != nil
	}
	if len(e.steps) > 0 {
		s.stepsDone, s.stepsTotal, s.currentStep, _ = stepChecklistProgress(e.steps)
	}
	// Pending permission/question cards only keep the group active while the
	// run itself is still active; a finished or stopped run always collapses.
	if urgent && (activeTeamStep || a.detail != nil && a.detail.Active) {
		s.active = true
	}
	if s.active && len(e.process) > 0 && e.process[len(e.process)-1].kind == agentrun.KindReasoning {
		s.liveThinking = true
	}
	if !s.active {
		s.duration = processDuration(e)
	}
	return s
}

func processHeaderLabel(s processSummary) string {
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
		return "已处理"
	}
}

func (a *app) processToolCard(cx *el.Context, items []*entry, active, isTail bool) el.Element {
	card := el.Div().WFull().Bg(theme.Surface).Border(1, seamColor).Rounded(11).
		Decorate(func(gtx core.C, draw func()) {
			defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(11)).Push(gtx.Ops).Pop()
			draw()
		})
	for i, item := range items {
		if i > 0 {
			card.Child(el.Div().H(el.Dp(1)).WFull().Bg(seamColor))
		}
		running := active && isTail && i == len(items)-1 && item.kind == agentrun.KindToolUse && !item.settled && !item.failed
		stalled := !item.settled && !running && !active
		card.Child(a.processItem(cx, item, running, stalled))
	}
	return card
}

func (a *app) processGroup(cx *el.Context, e *entry) el.Element {
	s := a.processState(e)
	a.syncProcessCollapse(e.key, s.active)
	label := processHeaderLabel(s)
	expandByDefault := s.active && !a.teamSession()
	open := a.conversationOpen(e.key, expandByDefault)
	caret := "chevron-right"
	if open {
		caret = "chevron-down"
	}
	muted := theme.Muted
	metaColor := mixColor(muted, theme.Bg, .72)
	row := el.Div().ID(e.key).Name(label).Role("button").Focusable(true).CursorPointer().Row().Items(el.Center).Gap(6).MinH(el.Dp(30)).Py(4).Px(2).NoShrink().
		OnClick(func() { a.toggleConversation(e.key, expandByDefault) }).FocusStyle(neutralFocus)
	row.Child(el.Text(label).TextSize(13).TextColor(muted).MaxLines(1))
	if s.stepsTotal > 0 && s.tools > 0 {
		row.Child(el.Text("·").TextSize(12).TextColor(metaColor), el.Text(fmt.Sprintf("%d/%d 步骤", s.stepsDone, s.stepsTotal)).TextSize(12).TextColor(metaColor).MaxLines(1))
	}
	if !s.active && s.duration != "" {
		row.Child(el.Text("·").TextSize(12).TextColor(metaColor), el.Text(s.duration).TextSize(12).TextColor(metaColor).MaxLines(1))
	}
	if s.failed > 0 {
		row.Child(el.Text("·").TextSize(12).TextColor(metaColor), el.Text(toolstatus.ErrorCount(s.failed)).TextSize(12).TextColor(muted).MaxLines(1))
	}
	row.Child(uiassets.Lucide(cx, caret, 14, metaColor))
	header := el.Div().WFull().Row().Items(el.Center).Gap(10).Pb(2).Child(row)
	// A subtle horizontal rule frames the collapsed working trace against the
	// final conclusion below, matching Codex / AGY's process-vs-answer rhythm.
	header.Child(el.Div().Grow().W(el.Dp(0)).H(el.Dp(1)).Bg(mixColor(seamColor, theme.Bg, .65)))
	group := el.Div().WFull().Child(header)
	if !open {
		if s.active && a.teamSession() {
			// Keep requests actionable even if the owner never opens the trace.
			for i, item := range e.process {
				if item.permission != nil || item.question != nil {
					group.Child(a.requestMessage(cx, item))
				} else if i == s.lastTool {
					group.Child(a.processToolCard(cx, e.process[i:i+1], true, i == len(e.process)-1))
				}
			}
		}
		return group
	}
	showInlineSteps := len(e.steps) > 0 && !a.isLiveStepsDocked(e.key)
	// Pure steps group without extra reasoning/tools renders the checklist directly
	// once settled (while active, the pinned live steps dock above the composer owns it).
	if len(e.process) == 0 && len(e.steps) > 0 {
		if showInlineSteps {
			group.Child(el.Div().WFull().Pt(2).Pb(4).Child(a.stepChecklistCard(cx, e.key+"/steps", e.steps)))
		}
		return group
	}
	// Pure tool groups render directly as a single bordered card without extra
	// left indentation.
	if s.thoughts == 0 && !showInlineSteps {
		group.Child(a.processToolCard(cx, e.process, s.active, true))
		return group
	}
	// Unified chronological timeline: step checklist (when settled/expanded),
	// quiet reasoning prose, and bordered tool cards along a subtle vertical rail.
	railColor := mixColor(seamColor, theme.Bg, .75)
	timeline := el.Div().WFull().Gap(8).Pl(14).Pt(2).Pb(6).
		Decorate(func(gtx core.C, draw func()) {
			draw()
			x := gtx.Dp(5)
			w := max(1, gtx.Dp(1))
			top := gtx.Dp(4)
			bottom := gtx.Constraints.Max.Y - gtx.Dp(6)
			if bottom > top {
				paint.FillShape(gtx.Ops, railColor, clip.Rect(image.Rect(x, top, x+w, bottom)).Op())
			}
		})
	if showInlineSteps {
		timeline.Child(a.stepChecklistCard(cx, e.key+"/steps", e.steps))
	}
	for i := 0; i < len(e.process); {
		item := e.process[i]
		if item.kind == agentrun.KindReasoning {
			prose := el.Div().WFull().Gap(6).Px(2).Py(2)
			for i < len(e.process) && e.process[i].kind == agentrun.KindReasoning {
				r := e.process[i]
				if text := strings.TrimSpace(r.text); text != "" {
					prose.Child(el.Text(text).ID("reasoning/" + r.key).Selectable().TextSize(13).LineHeight(1.6).TextColor(muted))
				}
				i++
			}
			timeline.Child(prose)
			continue
		}
		if item.permission != nil || item.question != nil {
			card := el.Div().WFull().Bg(theme.Surface).Border(1, seamColor).Rounded(11).
				Decorate(func(gtx core.C, draw func()) {
					defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(11)).Push(gtx.Ops).Pop()
					draw()
				}).Child(a.requestMessage(cx, item))
			timeline.Child(card)
			i++
			continue
		}
		start := i
		for i < len(e.process) && e.process[i].kind != agentrun.KindReasoning && e.process[i].permission == nil && e.process[i].question == nil {
			i++
		}
		timeline.Child(a.processToolCard(cx, e.process[start:i], s.active, i == len(e.process)))
	}
	group.Child(timeline)
	return group
}

func toolDisplay(e *entry) (title, body, icon string) {
	body = strings.TrimSpace(e.text)
	icon = "wrench"
	if e.kind == agentrun.KindContextCompaction {
		title = "上下文已压缩"
		var usage struct{ BeforeTokens, AfterTokens int }
		if json.Unmarshal([]byte(body), &usage) == nil && usage.BeforeTokens > usage.AfterTokens && usage.AfterTokens > 0 {
			title += fmt.Sprintf(" · %d → %d tokens", usage.BeforeTokens, usage.AfterTokens)
		}
		return title, body, "minimize-2"
	}
	if e.kind == agentrun.KindToolResult {
		return "工具结果 · 未找到对应调用", body, icon
	}
	if e.kind == agentrun.KindFileChange {
		return "修改文件 · " + firstLine(body), body, "file-diff"
	}
	name, target, description := "", "", ""
	isPathTarget := false
	var args map[string]any
	if start := strings.Index(body, " {"); start > 0 && json.Unmarshal([]byte(body[start+1:]), &args) == nil {
		name = strings.TrimSpace(body[:start])
		description, _ = args["description"].(string)
		if description == "" {
			description, _ = args["toolSummary"].(string)
		}
		for _, key := range []string{"command", "cmd", "CommandLine", "file_path", "filePath", "path", "Path", "query", "url", "prompt"} {
			if value, ok := args[key].(string); ok && strings.TrimSpace(value) != "" {
				target = value
				isPathTarget = key == "file_path" || key == "filePath" || key == "path" || key == "Path"
				break
			}
		}
		data, _ := json.MarshalIndent(args, "", "  ")
		body = string(data)
	}
	lower := strings.ToLower(name)
	if name == "" {
		lower = strings.ToLower(strings.TrimSpace(e.text))
	}
	action := "调用工具"
	switch {
	case lower == "read" || lower == "read_file" || strings.HasSuffix(lower, "/read") || strings.HasSuffix(lower, ".read"):
		action, icon = "读取文件", "book-open"
	case lower == "write" || lower == "edit" || lower == "edit_file" || lower == "write_file" || strings.HasSuffix(lower, "/edit") || strings.HasSuffix(lower, ".edit"):
		action, icon = "修改文件", "file-diff"
	case lower == "grep" || lower == "glob" || lower == "search":
		action, icon = "搜索", "search"
	case lower == "fetch":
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
	if description != "" {
		title = action + " · " + description
	} else if target != "" {
		title = action + " · " + firstLine(target)
	} else if name != "" {
		title = action + " · " + name
	} else {
		title = action + " · " + firstLine(body)
	}
	return
}

// toolDuration is a finished call's time to its last result. A running call
// shows none: a ticking clock would repaint the whole window every second and
// keep it from going idle while the call's output is folded.
func toolDuration(e *entry) string {
	if e.kind != agentrun.KindToolUse || e.at.IsZero() || !e.settled || len(e.details) == 0 {
		return ""
	}
	end := e.details[len(e.details)-1].at
	if end.Before(e.at) {
		return ""
	}
	d := end.Sub(e.at)
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
	}
	s := int(d.Round(time.Second).Seconds())
	return fmt.Sprintf("%dm %ds", s/60, s%60)
}

// processItem draws one tool row of a process card the way the Wails client
// does: a quiet row (icon, title, time and duration, a state mark only when
// not plainly done) that opens into labelled command and result blocks.
// Thoughts never reach the card; processGroup draws them as prose.
func (a *app) processItem(cx *el.Context, e *entry, running, stalled bool) el.Element {
	if e.kind == agentrun.KindFileChange {
		return a.fileChangeCards(cx, e)
	}
	if e.permission != nil || e.question != nil {
		return a.requestMessage(cx, e)
	}
	open := a.conversationOpen(e.key, false)
	caret := "chevron-right"
	if open {
		caret = "chevron-down"
	}
	muted := theme.Muted
	toggle := func() { a.toggleConversation(e.key, false) }
	row := func(name string) *el.DivEl {
		return el.Div().ID(e.key).Role("button").Name(name).Focusable(true).CursorPointer().Row().Items(el.Center).Gap(8).MinH(el.Dp(36)).Px(12).
			OnClick(toggle).Hover(func(s *el.Style) { s.Bg(mixColor(theme.Subtle, theme.Surface, .58)) }).FocusStyle(neutralFocus)
	}
	iconBox := func(name string, size float32, c color.NRGBA) el.Element {
		return el.Div().Size(el.Dp(20)).Center().NoShrink().Child(uiassets.Lucide(cx, name, size, c))
	}
	memo := a.toolMemo(e)
	title, icon := memo.title, memo.icon
	heading := el.Div().Grow().W(el.Dp(0)).Row().Items(el.Center).Gap(12)
	titleColor := muted
	if open {
		titleColor = theme.Text
	}
	heading.Child(el.Text(title).TextSize(13).Medium().TextColor(titleColor).MaxLines(1).Grow().W(el.Dp(0)))
	calledAt := ""
	if !e.at.IsZero() {
		calledAt = e.at.Local().Format("15:04")
	}
	metadataColor := mixColor(muted, theme.Surface, .82)
	// Fixed slots stay present even when historical records lack metadata.
	metadata := el.Div().Row().Items(el.Center).Gap(8).NoShrink().Child(
		el.Div().W(el.Dp(40)).NoShrink().Items(el.End).Child(el.Text(calledAt).TextSize(11).TextColor(metadataColor)),
		el.Div().W(el.Dp(66)).NoShrink().Items(el.End).Child(el.Text(toolDuration(e)).TextSize(11).TextColor(metadataColor)),
	)
	stateIcon, stateColor, stateName := "", muted, "完成"
	switch {
	case e.failed:
		stateIcon, stateColor, stateName = "triangle-alert", theme.Danger, "失败"
	case running:
		stateColor, stateName = theme.Info, "执行中"
	case stalled && e.kind == agentrun.KindToolUse:
		stateIcon, stateName = "clock", "未完成"
	}
	state := el.Div().W(el.Dp(18)).H(el.Dp(20)).Center().NoShrink().Role("status").Name(stateName)
	if stateIcon != "" {
		state.Child(uiassets.Lucide(cx, stateIcon, 13, stateColor))
	} else if running {
		state.Child(el.Div().Size(el.Dp(6)).Rounded(3).Bg(stateColor))
	}
	summary := row(title).Child(iconBox(icon, 16, muted), heading, state, metadata, el.Div().W(el.Dp(16)).Center().NoShrink().Opacity(.7).Child(uiassets.Lucide(cx, caret, 15, muted)))
	// Keep the copy target outside the disclosure's click area.
	copySlot := el.Div().Absolute().Top(4).Right(6).Size(el.Dp(28)).Center()
	if label := a.toolCopyLabel(e); label != "" {
		copySlot.Child(a.conversation.toolCopies.render(cx, "row/"+e.key, label, func() string { return a.toolCopyText(e) }, false))
	}
	item := el.Div().WFull().Child(el.Div().WFull().Child(summary.WFull().Pr(40), copySlot))
	switch {
	case e.failed:
		item.Bg(mixColor(theme.Danger, theme.Surface, .06))
	case running:
		item.Bg(mixColor(theme.Info, theme.Surface, .06))
	case open:
		item.Bg(mixColor(theme.Subtle, theme.Surface, .28))
	}
	if open {
		label := "参数"
		if icon == "square-terminal" {
			label = "命令"
		}
		if e.kind == agentrun.KindToolResult {
			label = "结果"
		}
		if e.kind == agentrun.KindContextCompaction {
			label = "压缩详情"
		}
		content := el.Div().Gap(12).Pt(11).Pr(12).Pb(13).Pl(40)
		showFailure := func(result *entry) {
			if result.failed {
				if reason := toolstatus.Failure(result.commandFailure, result.text); reason != "" {
					content.Child(el.Text(reason).TextSize(12).Medium().TextColor(theme.Danger))
				}
			}
		}
		if e.kind == agentrun.KindToolResult {
			showFailure(e)
		}
		if e.kind == agentrun.KindToolUse && strings.HasSuffix(title, "参数未保存") {
			content.Child(el.Text("这条记录未保存工具参数").TextSize(12).TextColor(muted))
		} else {
			for i, section := range a.toolSections(e, label) {
				content.Child(a.toolCodeSection(cx, section, fmt.Sprintf("%s/command/%d", e.key, i)))
			}
		}
		for i, detail := range e.details {
			showFailure(detail)
			if strings.TrimSpace(detail.text) != "" {
				content.Child(a.toolCodeSection(cx, toolCodeContent{"结果", a.toolResultLanguage(e, detail), detail.text}, fmt.Sprintf("%s/result/%d", e.key, i)))
			}
		}
		item.Child(el.Div().H(el.Dp(1)).WFull().Bg(seamColor), content)
	}
	return item
}

func newConversationDocument(source string) *markdown.Doc {
	// Keep headings, quotes and body text in one selection controller.
	return markdown.New(source)
}

func (a *app) conversationSource(key, text string, user bool) *markdown.Doc {
	return syncMessageDocument(a.docs, key, text, func(doc *markdown.Doc) {
		doc.TableDividers(!a.ui.Preferences.HideTableDividers)
		images := newConversationMarkdownImages(doc, a.openConversationLink, func(preview *attachmentImagePreview) { a.conversation.markdownPreview = preview })
		plugins := []markdown.Plugin{images.plugin()}
		if a.teamSession() {
			plugins = append(plugins, teamHeadingPlugin())
		}
		if user {
			plugins = append(plugins, userMessageMarkdownPlugin())
		}
		doc.ImageLoader(images.load).Plugins(plugins...)
		if a.conversation.markdownImages == nil {
			a.conversation.markdownImages = map[string]*conversationMarkdownImages{}
		}
		a.conversation.markdownImages[key] = images
	})
}

func syncMessageDocument(docs map[string]*markdown.Doc, key, text string, configure func(*markdown.Doc)) *markdown.Doc {
	doc := docs[key]
	if doc == nil || !strings.HasPrefix(text, doc.Source()) {
		// SetSource clears the entire SelectionGroup, including a selection
		// in an unrelated reply. Replacing only this document lets SetDocuments
		// retain endpoints in the other replies by their document identity.
		doc = newConversationDocument(text)
		configure(doc)
		docs[key] = doc
	} else if previous := doc.Source(); text != previous {
		// Durable snapshots can append text without the streaming flag too.
		// Both live tokens and those snapshots must preserve selected text.
		doc.Append(text[len(previous):])
	}
	return doc
}

type conversationDocView struct {
	root               *el.RootWidget
	doc                *markdown.Doc
	hug                bool
	expanded, overflow bool
	previewHeight      unit.Dp
	// The hugged bubble's natural width, kept until its text or scale
	// changes: shaping a long prompt on every frame cost every frame.
	hugText  string
	hugPx    int
	hugWidth int
}

func (a *app) conversationDocument(cx *el.Context, e *entry, hug bool) el.Element {
	if a.conversation.views == nil {
		a.conversation.views = map[string]*conversationDocView{}
	}
	doc := a.conversationSource(e.key, e.text, e.user)
	doc.OnLink(a.openConversationLink)
	images := a.conversation.markdownImages[e.key]
	if images != nil && images.doc == doc {
		doc.OnLink(images.open)
	}
	doc.SetStreaming(e.streaming && a.detail != nil && a.detail.Active)
	return a.chatDocument(cx, a.conversation.views, e.key, doc, hug, e.user && a.teamSession())
}

// Share font scaling and wrapping across the team feed and the transcript.
// Each keeps its own document cache and selection group.
func (a *app) chatDocument(cx *el.Context, views map[string]*conversationDocView, key string, doc *markdown.Doc, hug, teamBubble bool) el.Element {
	v := views[key]
	if v == nil || v.doc != doc {
		v = &conversationDocView{doc: doc, hug: hug}
		// Embedded documents render in their own theme scope.
		v.root = el.Embed(el.ViewFunc(func(cx *el.Context) el.Element {
			if teamBubble {
				return teamBubbleContent(cx, func(cx *el.Context) el.Element { return renderConversationDocument(cx, doc) })
			}
			return renderConversationDocument(cx, doc)
		}))
		views[key] = v
	}
	return el.Widget(core.ViewportFunc(func(gtx core.C, visible image.Rectangle) core.D {
		gtx.Metric.PxPerSp *= chatFontSize(a.ui.Preferences.ChatFontSize) / float32(theme.BodySize)
		if hug {
			gtx.Constraints.Min.X = 0
			source := doc.Source()
			px := gtx.Sp(theme.BodySize)
			if v.hugText != source || v.hugPx != px {
				shaper := theme.Material.Shaper
				// Measure with the same configured face used by Markdown.
				shaper.LayoutString(text.Parameters{Font: font.Font{Typeface: theme.Material.Face}, PxPerEm: fixed.I(px), MaxWidth: 1 << 20}, source)
				width := 0
				for glyph, ok := shaper.NextGlyph(); ok; glyph, ok = shaper.NextGlyph() {
					width = max(width, (glyph.X + glyph.Advance).Ceil())
				}
				v.hugText, v.hugPx, v.hugWidth = source, px, width
			}
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, v.hugWidth+gtx.Dp(2))
		}
		dims := v.root.LayoutIn(gtx, visible, cx)
		// A single rich-text block can shrink to the preview height before
		// Markdown checks its children for overflow. Keep the full text reachable.
		overflow := doc.IsClamped() || (v.previewHeight > 0 && dims.Size.Y >= gtx.Dp(v.previewHeight))
		if hug && !v.expanded && v.overflow != overflow {
			v.overflow = overflow
			a.invalidateConversationEntry(key)
			gtx.Execute(op.InvalidateCmd{})
		}
		return dims
	}))
}

// Long user messages follow the Wails preview budget; the stored source and
// copy action always retain the complete message.
func (a *app) userMessageContent(cx *el.Context, e *entry) el.Element {
	document := a.conversationDocument(cx, e, true)
	v := a.conversation.views[e.key]
	_, height := cx.ViewportSize()
	limit := min(float32(440), max(float32(1), height*.52))
	v.previewHeight = unit.Dp(limit)
	if v.expanded {
		v.previewHeight = 0
	}
	v.doc.MaxHeight(v.previewHeight)
	preview := el.Div().Child(document).Decorate(func(gtx core.C, draw func()) {
		draw()
		if !v.overflow || v.expanded {
			return
		}
		bottom := gtx.Constraints.Max.Y
		top := max(0, bottom-gtx.Dp(76))
		defer clip.Rect(image.Rect(0, top, gtx.Constraints.Max.X, bottom)).Push(gtx.Ops).Pop()
		transparent := theme.Subtle
		transparent.A = 0
		paint.LinearGradientOp{Stop1: f32.Pt(0, float32(top)), Stop2: f32.Pt(0, float32(top)+float32(bottom-top)*.88), Color1: transparent, Color2: theme.Subtle}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
	})
	body := el.Div().Child(preview)
	if v.overflow || v.expanded {
		label, caret := "显示更多", "chevron-down"
		if v.expanded {
			label, caret = "收起", "chevron-up"
		}
		disclosure := el.Div().ID("message/"+e.key+"/disclosure").Name(label).Role("button").Focusable(true).CursorPointer().Row().Items(el.Center).Gap(5).H(el.Dp(32)).Px(2).Rounded(6).
			FocusStyle(neutralFocus).Hover(func(s *el.Style) { s.Bg(theme.SubtleHover) }).
			OnClick(func() { v.expanded = !v.expanded; a.invalidateConversationEntry(e.key) }).
			Child(el.Text(label).TextSize(13).TextColor(theme.Muted), uiassets.Lucide(cx, caret, 15, theme.Muted))
		body.Child(el.Div().Row().Items(el.Center).Pt(5).Child(disclosure))
	}
	return body
}

func (a *app) messageActions(cx *el.Context, e *entry, user bool) el.Element {
	id := "message/" + e.key
	if a.conversation.copyButtons == nil {
		a.conversation.copyButtons = map[string]*kit.CopyButtonView{}
	}
	copyButton := a.conversation.copyButtons[e.key]
	if copyButton == nil {
		key := e.key
		copyButton = kit.CopyButton(func() string {
			if doc := a.docs[key]; doc != nil {
				if e.recipient != "" {
					return "@" + e.recipient + "\n" + doc.Source()
				}
				return doc.Source()
			}
			return ""
		})
		a.conversation.copyButtons[key] = copyButton
		copyButton.Content(el.ViewFunc(func(cx *el.Context) el.Element {
			icon := "copy"
			if copyButton.Copied() {
				icon = "check"
			}
			return uiassets.Lucide(cx, icon, 15, theme.Muted)
		}))
	}
	copied := copyButton.Copied()
	visible := cx.Hovered(id) || cx.Hovered(id+"/actions") || cx.FocusWithin(id+"/actions") || copied
	// The metadata row must not inherit a short message bubble's narrow width.
	actions := el.Div().ID(id + "/actions").Hover(func(*el.Style) {}).Absolute().Bottom(-28).W(el.Dp(132)).H(el.Dp(24)).Row().Items(el.Center).Gap(3)
	if user {
		actions.Right(0).Justify(el.End)
	} else {
		actions.Left(2)
	}

	label := "复制消息"
	if copied {
		label = "已复制"
	}
	control := copyButton.Render(cx)
	if box, ok := control.(*el.DivEl); ok {
		box.Name(label).Size(el.Dp(24)).MinH(el.Dp(24)).NoShrink().P(0).Center().FocusStyle(neutralFocus)
	}
	timestamp := el.Text(e.at.Local().Format("01/02 15:04")).MaxLines(1).NoShrink().TextSize(12).TextColor(theme.Muted)
	if !visible {
		timestamp.Opacity(0)
	}
	if user {
		actions.Child(timestamp, control)
	} else {
		actions.Child(control, timestamp.Px(3))
	}
	return actions
}
