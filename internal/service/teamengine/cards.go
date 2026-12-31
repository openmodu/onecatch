package teamengine

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

// This namespace never overlaps with a native decision or a job ID.
const DecisionPrefix = domain.HubEngine + "-"

var (
	cardID       = regexp.MustCompile("^([DLP]-[A-Z]?[0-9]{4,})\\b")
	letterChoice = regexp.MustCompile("^([A-Z])(?:\\s*[:：.]|$)")
	numberChoice = regexp.MustCompile("(?i)^([0-9]+|all|none)\\b")
)

// Match the buttons in Team Hub's src/state/hub.ts. The full wording stays
// visible on the card. The upstream daemon expects the short answer.
func cardChoices(ev Event) []string {
	var choices []string
	for _, label := range ev.Options {
		pattern := letterChoice
		if ev.Kind == "menu" || ev.Kind == "proposals" {
			pattern = numberChoice
		}
		if m := pattern.FindStringSubmatch(strings.TrimSpace(label)); m != nil {
			key := m[1]
			if pattern == numberChoice {
				key = strings.ToLower(key)
			}
			if !slices.Contains(choices, key) {
				choices = append(choices, key)
			}
		}
	}
	return choices
}

type dashboard struct {
	Active, Recent []struct {
		ID       string
		Activity *domain.Activity
		Steps    []domain.TaskStep
	}
	Decisions []struct {
		ID   string
		Kind string
		Held bool
	}
}

// The feed supplies the wording but only the current dashboard can tell
// whether a decision is waiting for the owner. Hide withdrawn and already
// answered cards even while the daemon is still processing its inbox.
func (c Connection) pendingCards(ctx context.Context, events []Event) (map[string]Event, error) {
	var status dashboard
	if err := c.request(ctx, "status", "", nil, &status); err != nil {
		return nil, err
	}
	return status.pending(events), nil
}

func (status dashboard) pending(events []Event) map[string]Event {
	asks := make(map[string]Event)
	done := make(map[string]bool)
	for _, ev := range events {
		switch {
		case ev.Kind == "owner" || ev.Withdrawn != "":
			done[ev.Ref] = true
			if ev.Kind == "owner" {
				done[cardID.FindString(strings.TrimSpace(ev.Text))] = true
			}
		case ev.Kind == "menu" || ev.Kind == "decision" || ev.Kind == "login" || ev.Kind == "proposals":
			if ev.Ref != "" && cardID.FindString(ev.Ref) == ev.Ref {
				asks[ev.Ref] = ev
			}
		}
	}
	for id := range done {
		delete(asks, id)
	}
	open := make(map[string]Event)
	for _, d := range status.Decisions {
		if ev, ok := asks[d.ID]; ok && (d.Held || d.Kind == "proposals" || d.Kind == "login") && ev.Kind == d.Kind {
			open[d.ID] = ev
		}
	}
	return open
}

func (c Connection) Answer(ctx context.Context, id, answer string) error {
	answer = strings.TrimSpace(answer)
	if id == "" || cardID.FindString(id) != id || answer == "" || len(answer) > 16000 {
		return errors.New("请检查团队决定编号和回答")
	}
	var data struct {
		Events []Event
	}
	if err := c.request(ctx, "feed", "", nil, &data); err != nil {
		return err
	}
	pending, err := c.pendingCards(ctx, data.Events)
	if err != nil {
		return err
	}
	if _, ok := pending[id]; !ok {
		return errors.New("团队决定已处理、撤回或失效，请刷新后确认")
	}
	// A stable client ID deduplicates concurrent desktop/phone submissions.
	// Naming the card in the text prevents a custom answer beginning with
	// another card ID from changing the destination.
	text := id + " " + answer
	ev, err := c.send(ctx, text, id, "", nil, "onecatch-"+id, false)
	if err == nil && ev.Text != text {
		return errors.New("该决定已有其他答复，请刷新后确认")
	}
	return err
}
