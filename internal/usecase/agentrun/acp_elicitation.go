package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type acpElicitationParams struct {
	SessionID       string          `json:"sessionId"`
	ToolCallID      string          `json:"toolCallId,omitempty"`
	Mode            string          `json:"mode,omitempty"`
	Message         string          `json:"message,omitempty"`
	RequestedSchema json.RawMessage `json:"requestedSchema,omitempty"`
}

type acpSchemaChoice struct {
	Const       string `json:"const"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type acpSchemaItems struct {
	Type      string            `json:"type"`
	Enum      []string          `json:"enum"`
	EnumNames []string          `json:"enumNames"`
	AnyOf     []acpSchemaChoice `json:"anyOf"`
	OneOf     []acpSchemaChoice `json:"oneOf"`
}

type acpSchemaProp struct {
	Type        string            `json:"type"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Format      string            `json:"format"`
	Enum        []string          `json:"enum"`
	EnumNames   []string          `json:"enumNames"`
	OneOf       []acpSchemaChoice `json:"oneOf"`
	AnyOf       []acpSchemaChoice `json:"anyOf"`
	Items       *acpSchemaItems   `json:"items"`
}

type acpSchemaPropEntry struct {
	key  string
	prop acpSchemaProp
}

type acpElicitationChoice struct {
	value string
	label string
}

type acpElicitationField struct {
	key         string
	writeInKey  string
	propType    string
	multiSelect bool
	choices     []acpElicitationChoice
	question    UserInputQuestion
}

type acpElicitationForm struct {
	request UserInputRequest
	fields  []acpElicitationField
}

func (c *acpClient) closePendingElicitations() {
	if c.turnCancel != nil {
		c.turnCancel()
	}
	c.elicitationWG.Wait()
}

func (c *acpClient) handleElicitation(ctx context.Context, envelope acpEnvelope, req Request, line string, sink Sink) {
	if !c.launch.supportsUserInput {
		_ = c.send(map[string]any{
			"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
			"error": map[string]any{"code": -32601, "message": "elicitation not supported by OneCatch"},
		})
		return
	}
	var params acpElicitationParams
	if err := json.Unmarshal(envelope.Params, &params); err != nil {
		_ = c.send(map[string]any{
			"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
			"error": map[string]any{"code": -32602, "message": "invalid elicitation request"},
		})
		return
	}
	if params.Mode != "" && params.Mode != "form" {
		_ = c.send(map[string]any{
			"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
			"error": map[string]any{"code": -32601, "message": fmt.Sprintf("elicitation mode %q not supported", params.Mode)},
		})
		return
	}

	rawID := strings.Trim(string(envelope.ID), `"`)
	parts := []string{string(c.launch.runtime) + "-input"}
	if stepID := strings.TrimSpace(req.StepRunID); stepID != "" {
		parts = append(parts, stepID)
	}
	if toolCallID := strings.TrimSpace(params.ToolCallID); toolCallID != "" {
		parts = append(parts, toolCallID)
	}
	parts = append(parts, rawID)
	requestID := strings.Join(parts, "-")

	form, err := parseACPElicitationForm(params, requestID)
	if err != nil {
		_ = c.send(map[string]any{
			"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
			"error": map[string]any{"code": -32602, "message": err.Error()},
		})
		return
	}
	if req.UserInputHandler == nil || ctx.Err() != nil {
		_ = c.send(map[string]any{
			"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
			"result": map[string]any{"action": "cancel"},
		})
		return
	}

	at := c.now()
	c.closeMessageStream(at, sink)
	c.closeReasoningStream(at, sink)
	input := form.request
	sink(Event{Kind: KindUserInputRequest, UserInput: &input, Raw: line, At: at})

	waitCtx := c.turnCtx
	if waitCtx == nil {
		waitCtx = ctx
	}
	rpcID := append(json.RawMessage(nil), envelope.ID...)

	c.elicitationWG.Add(1)
	go func() {
		defer c.elicitationWG.Done()
		response, handlerErr := req.UserInputHandler(waitCtx, input)
		if handlerErr != nil || waitCtx.Err() != nil {
			deliverACPAnswer(response, errors.New("ACP turn ended"))
			closed := UserInputResponse{Closed: true}
			sink(Event{Kind: KindUserInputResolved, UserInput: &input, UserInputResponse: &closed, Raw: line, At: c.now()})
			return
		}
		if !response.Cancelled {
			for _, q := range input.Questions {
				if strings.TrimSpace(response.Answers[q.ID]) == "" {
					response.Cancelled = true
					response.Answers = nil
					break
				}
			}
		}
		var result map[string]any
		if response.Cancelled {
			result = map[string]any{"action": "cancel"}
		} else {
			result = map[string]any{
				"action":  "accept",
				"content": form.buildContent(response.Answers),
			}
		}
		sendErr := c.send(map[string]any{
			"jsonrpc": "2.0",
			"id":      rpcID,
			"result":  result,
		})
		deliverACPAnswer(response, sendErr)
		resolved := response
		if sendErr != nil {
			resolved = UserInputResponse{Closed: true}
		} else {
			resolved.Answers = scrubSecretAnswers(input.Questions, response.Answers)
		}
		resolved.Delivered = nil
		sink(Event{Kind: KindUserInputResolved, UserInput: &input, UserInputResponse: &resolved, Raw: line, At: c.now()})
	}()
}

func deliverACPAnswer(response UserInputResponse, err error) {
	if response.Delivered != nil {
		select {
		case response.Delivered <- err:
		default:
		}
	}
}

func scrubSecretAnswers(questions []UserInputQuestion, in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	for _, q := range questions {
		if q.IsSecret {
			delete(out, q.ID)
		}
	}
	return out
}

func parseACPElicitationForm(params acpElicitationParams, requestID string) (acpElicitationForm, error) {
	if len(bytes.TrimSpace(params.RequestedSchema)) == 0 {
		return acpElicitationForm{}, errors.New("missing requestedSchema")
	}
	var schema struct {
		Type       string          `json:"type"`
		Properties json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(params.RequestedSchema, &schema); err != nil {
		return acpElicitationForm{}, fmt.Errorf("decode requestedSchema: %w", err)
	}
	if schema.Type != "" && schema.Type != "object" {
		return acpElicitationForm{}, fmt.Errorf("unsupported requestedSchema type %q", schema.Type)
	}
	entries, err := decodeOrderedSchemaProperties(schema.Properties)
	if err != nil {
		return acpElicitationForm{}, err
	}
	if len(entries) == 0 {
		return acpElicitationForm{}, errors.New("requestedSchema has no properties")
	}

	byKey := make(map[string]acpSchemaProp, len(entries))
	for _, entry := range entries {
		byKey[entry.key] = entry.prop
	}
	consumed := make(map[string]bool)
	for _, entry := range entries {
		if !acpPropHasChoices(entry.prop) {
			continue
		}
		otherKey := entry.key + "_other"
		if other, ok := byKey[otherKey]; ok && acpPropIsPlainString(other) {
			consumed[otherKey] = true
		}
	}

	fields := make([]acpElicitationField, 0, len(entries))
	for _, entry := range entries {
		if consumed[entry.key] {
			continue
		}
		field, err := buildACPElicitationField(entry.key, entry.prop, byKey, consumed, params.Message)
		if err != nil {
			return acpElicitationForm{}, err
		}
		fields = append(fields, field)
	}
	if len(fields) == 0 {
		return acpElicitationForm{}, errors.New("requestedSchema has no form questions")
	}

	// Go servers (including agy) serialize map properties lexicographically
	// (`q1`, `q10`, `q2`). When all keys follow `q<N>`, restore numeric order.
	if allNumberedQuestionKeys(fields) {
		sort.SliceStable(fields, func(i, j int) bool {
			ni, _ := acpQuestionKeyNumber(fields[i].key)
			nj, _ := acpQuestionKeyNumber(fields[j].key)
			return ni < nj
		})
	}

	questions := make([]UserInputQuestion, len(fields))
	for i, field := range fields {
		questions[i] = field.question
	}
	return acpElicitationForm{
		request: UserInputRequest{
			ID:              requestID,
			Questions:       questions,
			WaitForDelivery: true,
		},
		fields: fields,
	}, nil
}

func decodeOrderedSchemaProperties(raw json.RawMessage) ([]acpSchemaPropEntry, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("decode properties: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, errors.New("requestedSchema.properties must be an object")
	}
	var entries []acpSchemaPropEntry
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("decode property key: %w", err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, errors.New("invalid property key")
		}
		var prop acpSchemaProp
		if err := dec.Decode(&prop); err != nil {
			return nil, fmt.Errorf("decode property %q: %w", key, err)
		}
		entries = append(entries, acpSchemaPropEntry{key: key, prop: prop})
	}
	return entries, nil
}

func acpPropHasChoices(prop acpSchemaProp) bool {
	if prop.Type == "array" {
		return prop.Items != nil && (len(prop.Items.AnyOf) > 0 || len(prop.Items.OneOf) > 0 || len(prop.Items.Enum) > 0)
	}
	return (prop.Type == "" || prop.Type == "string") && (len(prop.OneOf) > 0 || len(prop.AnyOf) > 0 || len(prop.Enum) > 0)
}

func acpPropIsPlainString(prop acpSchemaProp) bool {
	return (prop.Type == "" || prop.Type == "string") && len(prop.OneOf) == 0 && len(prop.AnyOf) == 0 && len(prop.Enum) == 0
}

func buildACPElicitationField(key string, prop acpSchemaProp, byKey map[string]acpSchemaProp, consumed map[string]bool, fallbackMessage string) (acpElicitationField, error) {
	prompt := strings.TrimSpace(prop.Title)
	if prompt == "" {
		prompt = strings.TrimSpace(prop.Description)
	}
	if prompt == "" {
		prompt = strings.TrimSpace(fallbackMessage)
	}
	if prompt == "" {
		prompt = key
	}

	field := acpElicitationField{
		key:      key,
		propType: prop.Type,
		question: UserInputQuestion{
			ID:       key,
			Question: prompt,
			IsSecret: strings.EqualFold(strings.TrimSpace(prop.Format), "password"),
		},
	}
	if field.propType == "" {
		field.propType = "string"
	}

	switch field.propType {
	case "array":
		if prop.Items == nil || (len(prop.Items.AnyOf) == 0 && len(prop.Items.OneOf) == 0 && len(prop.Items.Enum) == 0) {
			return acpElicitationField{}, fmt.Errorf("unsupported array property %q", key)
		}
		field.multiSelect = true
		field.question.MultiSelect = true
		choices, options := extractACPChoices(prop.Items.AnyOf, prop.Items.OneOf, prop.Items.Enum, prop.Items.EnumNames)
		field.choices = choices
		field.question.Options = options
		if consumed[key+"_other"] {
			field.writeInKey = key + "_other"
		}
	case "string":
		if acpPropHasChoices(prop) {
			choices, options := extractACPChoices(prop.OneOf, prop.AnyOf, prop.Enum, prop.EnumNames)
			field.choices = choices
			field.question.Options = options
			if consumed[key+"_other"] {
				field.writeInKey = key + "_other"
			}
		}
	case "boolean":
		field.choices = []acpElicitationChoice{
			{value: "true", label: "Yes"},
			{value: "false", label: "No"},
		}
		field.question.Options = []UserInputOption{{Label: "Yes"}, {Label: "No"}}
	case "integer", "number":
		// Plain scalar input rendered as free text.
	default:
		return acpElicitationField{}, fmt.Errorf("unsupported property %q type %q", key, prop.Type)
	}
	_ = byKey
	return field, nil
}

func extractACPChoices(primary, secondary []acpSchemaChoice, enumVals, enumNames []string) ([]acpElicitationChoice, []UserInputOption) {
	source := primary
	if len(source) == 0 {
		source = secondary
	}
	if len(source) > 0 {
		choices := make([]acpElicitationChoice, 0, len(source))
		options := make([]UserInputOption, 0, len(source))
		for _, item := range source {
			label := strings.TrimSpace(item.Title)
			if label == "" {
				label = item.Const
			}
			if label == "" {
				continue
			}
			value := item.Const
			if value == "" {
				value = label
			}
			choices = append(choices, acpElicitationChoice{value: value, label: label})
			options = append(options, UserInputOption{Label: label, Description: strings.TrimSpace(item.Description)})
		}
		return choices, options
	}
	choices := make([]acpElicitationChoice, 0, len(enumVals))
	options := make([]UserInputOption, 0, len(enumVals))
	for i, val := range enumVals {
		label := val
		if i < len(enumNames) && strings.TrimSpace(enumNames[i]) != "" {
			label = strings.TrimSpace(enumNames[i])
		}
		choices = append(choices, acpElicitationChoice{value: val, label: label})
		options = append(options, UserInputOption{Label: label})
	}
	return choices, options
}

func allNumberedQuestionKeys(fields []acpElicitationField) bool {
	if len(fields) < 2 {
		return false
	}
	for _, field := range fields {
		if _, ok := acpQuestionKeyNumber(field.key); !ok {
			return false
		}
	}
	return true
}

func acpQuestionKeyNumber(key string) (int, bool) {
	if len(key) < 2 || key[0] != 'q' {
		return 0, false
	}
	n, err := strconv.Atoi(key[1:])
	return n, err == nil && n > 0
}

func (f acpElicitationForm) buildContent(answers map[string]string) map[string]any {
	content := make(map[string]any, len(f.fields))
	for _, field := range f.fields {
		raw := strings.TrimSpace(answers[field.key])
		if raw == "" {
			continue
		}
		if field.multiSelect {
			var selected []string
			seen := map[string]bool{}
			var others []string
			for _, part := range strings.Split(raw, "\n") {
				token := strings.TrimSpace(part)
				if token == "" {
					continue
				}
				if val, ok := matchACPChoice(field.choices, token); ok {
					if !seen[val] {
						seen[val] = true
						selected = append(selected, val)
					}
				} else {
					others = append(others, token)
				}
			}
			if len(selected) > 0 {
				content[field.key] = selected
			}
			if len(others) > 0 {
				if field.writeInKey != "" {
					content[field.writeInKey] = strings.Join(others, "\n")
				} else {
					content[field.key] = append(selected, others...)
				}
			}
			continue
		}

		switch field.propType {
		case "boolean":
			switch strings.ToLower(raw) {
			case "true", "yes", "1", "是":
				content[field.key] = true
			case "false", "no", "0", "否":
				content[field.key] = false
			default:
				content[field.key] = raw
			}
		case "integer":
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
				content[field.key] = n
			} else {
				content[field.key] = raw
			}
		case "number":
			if n, err := strconv.ParseFloat(raw, 64); err == nil {
				content[field.key] = n
			} else {
				content[field.key] = raw
			}
		default:
			if len(field.choices) > 0 {
				if val, ok := matchACPChoice(field.choices, raw); ok {
					content[field.key] = val
				} else if field.writeInKey != "" {
					content[field.writeInKey] = raw
				} else {
					content[field.key] = raw
				}
			} else {
				content[field.key] = raw
			}
		}
	}
	return content
}

func matchACPChoice(choices []acpElicitationChoice, token string) (string, bool) {
	for _, choice := range choices {
		if choice.label == token {
			return choice.value, true
		}
	}
	for _, choice := range choices {
		if choice.value == token {
			return choice.value, true
		}
	}
	return "", false
}
