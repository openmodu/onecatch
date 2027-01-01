package teamengine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/pkg/localfile"
)

type Connection struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	Host  string `json:"host"`
}

func (e Engine) Connection() (Connection, error) {
	var c Connection
	if err := localfile.ReadJSON(e.config(), &c); err != nil {
		if os.IsNotExist(err) {
			return Connection{}, errors.New("请先在自主团队页启动团队服务，或运行 onecatch team setup 和 onecatch team start")
		}
		return Connection{}, fmt.Errorf("无法读取团队服务配置 %w", err)
	}
	if c.Port < 1024 || c.Port > 65535 || c.Host == "" || len(c.Token) < 24 {
		return Connection{}, errors.New("无效的团队服务本机配置")
	}
	return c, nil
}
func (c Connection) URL() string { return fmt.Sprintf("http://127.0.0.1:%d", c.Port) }

var localHTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second}}

func (c Connection) request(ctx context.Context, path, contentType string, body io.Reader, dst any) error {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	return c.do(ctx, method, path, contentType, body, dst)
}

func (c Connection) do(ctx context.Context, method, path, contentType string, body io.Reader, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.URL()+"/api/"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := localHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接团队服务，请先在自主团队页启动服务 %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		var reason struct{ Error string }
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&reason) == nil && reason.Error != "" {
			return fmt.Errorf("团队服务请求失败 HTTP %d · %s", res.StatusCode, reason.Error)
		}
		return fmt.Errorf("团队服务请求失败 HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(dst)
}

func (c Connection) View(ctx context.Context, path string) (json.RawMessage, error) {
	if !slices.Contains([]string{"feed", "tasks", "status", "channels", "settings", "prs"}, path) {
		return nil, errors.New("不支持的查询")
	}
	var result json.RawMessage
	err := c.request(ctx, path, "", nil, &result)
	return result, err
}

type LoopResult struct {
	ID    string `json:"id,omitempty"`
	Text  string `json:"text"`
	Error bool   `json:"error,omitempty"`
}

func (c Connection) Loop(ctx context.Context, args string) (LoopResult, error) {
	var result LoopResult
	if err := c.post(ctx, "loop", map[string]string{"args": args}, &result); err != nil {
		return result, err
	}
	if result.Error {
		return result, errors.New(result.Text)
	}
	return result, nil
}

type Event struct {
	Loop        *LoopResult      `json:"loop,omitempty"`
	Priority    string           `json:"priority,omitempty"`
	Brief       *domain.BriefTag `json:"brief,omitempty"`
	Channel     string           `json:"channel,omitempty"`
	Thread      bool             `json:"thread,omitempty"`
	ID          string           `json:"id"`
	At          time.Time        `json:"ts"`
	From        string           `json:"from"`
	Kind        string           `json:"kind"`
	Text        string           `json:"text"`
	Ref         string           `json:"ref"`
	Options     []string         `json:"options,omitempty"`
	Attachments []string         `json:"attachments,omitempty"`
	Withdrawn   string           `json:"withdrawn,omitempty"`
}

func (c Connection) Send(ctx context.Context, text, reply, channel string, paths []string) (Event, error) {
	return c.send(ctx, text, reply, channel, paths, rand.Text(), false)
}

func (c Connection) send(ctx context.Context, text, reply, channel string, paths []string, clientID string, thread bool) (Event, error) {
	var ev Event
	images, err := worker.TeamImages(paths)
	if err != nil {
		return ev, err
	}
	if slices.ContainsFunc(images, func(img worker.UploadedImage) bool {
		return !worker.IsVideoMIME(img.MIMEType) && len(img.Data) > 10<<20
	}) {
		return ev, errors.New("单张图片不能超过 10 MiB")
	}
	var attachments []string
	for _, img := range images {
		endpoint := "uploads"
		if worker.IsVideoMIME(img.MIMEType) {
			endpoint = "media" // Team Hub accepts recordings on its authenticated media endpoint.
		}
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		hdr := textproto.MIMEHeader{}
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s%s"`, rand.Text(), worker.MediaExtension(img.MIMEType)))
		hdr.Set("Content-Type", img.MIMEType)
		if _, err := form.CreatePart(hdr); err != nil {
			return ev, err
		}
		// Stream the original bytes between the multipart headers and trailer.
		split := buf.Len()
		if err = form.Close(); err != nil {
			return ev, err
		}
		body := io.MultiReader(bytes.NewReader(buf.Bytes()[:split]), bytes.NewReader(img.Data), bytes.NewReader(buf.Bytes()[split:]))
		var upload struct {
			URL string `json:"url"`
		}
		if err = c.request(ctx, endpoint, form.FormDataContentType(), body, &upload); err != nil {
			return ev, err
		}
		if !mediaPath.MatchString(upload.URL) {
			return ev, errors.New("团队附件上传失败")
		}
		attachments = append(attachments, upload.URL)
	}
	data, err := json.Marshal(map[string]any{"text": text, "reply_to": reply, "channel": channel, "client_id": clientID, "thread": thread, "attachments": attachments})
	if err != nil {
		return ev, err
	}
	err = c.request(ctx, "messages", "application/json", bytes.NewReader(data), &ev)
	return ev, err
}

func (e Engine) projectFeed(s *domain.State, events []Event, pending map[string]Event, refs map[string][]string) {
	var read time.Time
	_ = localfile.ReadJSON(filepath.Join(e.Home, "read.json"), &read)
	reads := map[string]time.Time{}
	for _, ch := range s.Channels {
		var at time.Time
		if localfile.ValidID(ch.Slug) && localfile.ReadJSON(filepath.Join(e.Home, "read", ch.Slug+".json"), &at) == nil {
			reads[ch.Slug] = at
		}
	}
	projectEvents(s, events, pending, refs, read, reads)
}

func projectEvents(s *domain.State, events []Event, pending map[string]Event, refs map[string][]string, read time.Time, reads map[string]time.Time) {
	for _, ev := range events {
		kind, text := "brain", ev.Text
		if ev.Kind == "owner" {
			kind = "owner"
		}
		if ev.Ref != "" {
			text = ev.Ref + " · " + text
		}
		if ev.Withdrawn != "" {
			text += "\n已撤回 " + ev.Withdrawn
		} else if len(ev.Options) > 0 {
			text += "\n" + strings.Join(ev.Options, " · ")
		}
		item := domain.FeedItem{EventKind: ev.Kind, Priority: ev.Priority, Attachments: mediaRefs(ev.Attachments), Brief: ev.Brief, Topic: ev.Channel, ID: domain.HubEngine + "/" + ev.ID, From: ev.From, Kind: kind, Text: text, At: ev.At, Channels: slices.Clone(refs[ev.Ref]), Read: kind == "owner" || !ev.At.After(read)}
		if ev.Channel != "" {
			item.Channels = []string{ev.Channel}
		} else if ev.Withdrawn == "" && (strings.HasPrefix(ev.From, "hub") || ev.Kind == "system") {
			// Match channelDigest: service status messages stay in the main feed.
			item.Channels = nil
		}
		if domain.IsHubTask(ev.Ref) {
			item.JobID = ev.Ref
			item.TaskID = ev.Ref
		}
		for _, slug := range item.Channels {
			if at, ok := reads[slug]; ok && !ev.At.After(at) {
				item.Read = true
			}
		}
		if ask, ok := pending[ev.Ref]; ok && ask.ID == ev.ID {
			item.Kind, item.DecisionID = "decision", DecisionPrefix+ev.Ref
			s.Decisions = append(s.Decisions, domain.Decision{
				ID: item.DecisionID, Kind: domain.HubEngine, Question: "自主团队 · " + text,
				Options: cardChoices(ev), CreatedAt: ev.At,
			})
		}
		if !ev.Thread {
			s.Feed = append(s.Feed, item)
		}
	}
	slices.SortStableFunc(s.Feed, func(a, b domain.FeedItem) int { return a.At.Compare(b.At) })
}

// Old clients addressed the main feed using the installed package name.
// Only an exact match maps to the main feed, never an unknown topic.
func (e Engine) MainChannel(slug string) bool {
	if slug == "" {
		return true
	}
	if !strings.HasPrefix(slug, "external:") {
		return false
	}
	name, err := readPackageName(e.code())
	return err == nil && slug == "external:"+name
}

// DecisionID also handles replies from a phone with an older cached card.
func (e Engine) DecisionID(id string) string {
	if raw, ok := strings.CutPrefix(id, DecisionPrefix); ok {
		return raw
	}
	if cardID.MatchString(id) {
		return id
	}
	if name, err := readPackageName(e.code()); err == nil {
		return strings.TrimPrefix(id, name+"-")
	}
	return id
}

func (e Engine) MarkReadChannel(slug string) error {
	if !e.Configured() {
		return nil
	}
	if !e.MainChannel(slug) {
		if !localfile.ValidID(slug) {
			return errors.New("无效的团队服务话题")
		}
		return localfile.WriteJSONAtomic(filepath.Join(e.Home, "read", slug+".json"), time.Now().UTC())
	}
	return e.MarkRead()
}
func (e Engine) MarkRead() error {
	if _, err := os.Stat(e.config()); os.IsNotExist(err) {
		return nil
	}
	return localfile.WriteJSONAtomic(filepath.Join(e.Home, "read.json"), time.Now().UTC())
}

type MergeRequest struct {
	Repo   string  `json:"repo"`
	Number int     `json:"number"`
	Head   string  `json:"headSha"`
	Method string  `json:"method,omitempty"`
	Base   string  `json:"baseRef,omitempty"`
	Ledger *string `json:"ledgerSeen,omitempty"`
	OpID   string  `json:"opId,omitempty"`
}

// Only an explicit owner action can merge a PR, never a
// planner tool. The upstream queue rechecks the observed head before merging.
func (c Connection) Merge(ctx context.Context, r MergeRequest) (json.RawMessage, error) {
	if !repository.MatchString(r.Repo) || r.Number <= 0 || !revision.MatchString(r.Head) || !slices.Contains([]string{"", "merge", "squash", "rebase"}, r.Method) {
		return nil, errors.New("请核对仓库、PR 编号、完整的 40 位提交 SHA 和合并方式")
	}
	payload, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = c.request(ctx, "prs/merge", "application/json", bytes.NewReader(payload), &result)
	return result, err
}
