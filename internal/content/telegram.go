package content

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// Telegram posts into a channel through a bot that is an administrator
// there with the right to post. The requests follow the Bot API
// (core.telegram.org/bots/api, [TG-API]): sendMessage, sendPhoto,
// sendMediaGroup and sendRichMessage (Bot API 10.1+).
type Telegram struct {
	cfg TelegramConfig
	c   Client
}

// TelegramConfig configures the Telegram connector.
type TelegramConfig struct {
	HTTP *http.Client
	Now  func() time.Time
	// BaseURL is the Bot API server (default https://api.telegram.org).
	BaseURL string
}

// NewTelegram is the Telegram connector.
func NewTelegram(cfg TelegramConfig) *Telegram {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.telegram.org"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &Telegram{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// Destination is telegram.
func (t *Telegram) Destination() model.Destination { return model.DestTelegram }

type tgChat struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Username string `json:"username"`
}

type tgMessage struct {
	MessageID int64  `json:"message_id"`
	Chat      tgChat `json:"chat"`
}

// call is one Bot API method with a JSON body (or a multipart one), its
// result decoded into out. A refusal with parameters.retry_after is a
// temporary failure that waits that long.
func (t *Telegram) call(ctx context.Context, token, method string, body any, mp *cMultipartBody, out any) error {
	call := Call{Service: "telegram", Method: http.MethodPost, URL: t.cfg.BaseURL + "/bot" + token + "/" + method, Secrets: []string{token}}
	if mp != nil {
		call.Body, call.ContentType = mp.r, mp.ctype
	} else {
		call.JSON = body
	}
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
	}
	resp, err := t.c.Do(ctx, call, &env)
	if err != nil {
		if f, ok := AsFailure(err); ok {
			var e struct {
				Description string `json:"description"`
				ErrorCode   int    `json:"error_code"`
				Parameters  struct {
					RetryAfter int `json:"retry_after"`
				} `json:"parameters"`
			}
			if json.Unmarshal(resp.Body, &e) == nil {
				if e.Parameters.RetryAfter > 0 {
					f.Temporary = true
					f.RetryAfter = time.Duration(e.Parameters.RetryAfter) * time.Second
				}
				if e.ErrorCode != 0 {
					f.Code = strconv.Itoa(e.ErrorCode)
				}
			}
			// The bot was removed or lost its rights: the owner must act.
			if f.Status == http.StatusForbidden {
				f.Expired = true
			}
		}
		return err
	}
	if !env.OK {
		return Permanent("telegram: %s refused: %s", method, env.Description)
	}
	if out != nil {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return Permanent("telegram: the answer of %s does not decode: %v", method, err)
		}
	}
	return nil
}

// Connect checks the bot token and that the bot may post in the channel.
func (t *Telegram) Connect(ctx context.Context, values map[string]string) (Credentials, Identity, error) {
	var cr Credentials
	var id Identity
	token := strings.TrimSpace(values["bot_token"])
	chat := strings.TrimSpace(values["chat_id"])
	if token == "" || chat == "" {
		return cr, id, Permanent("telegram: give the bot token and the channel")
	}
	if !strings.HasPrefix(chat, "@") && !strings.HasPrefix(chat, "-") {
		if _, err := strconv.ParseInt(chat, 10, 64); err != nil {
			chat = "@" + strings.TrimPrefix(strings.TrimPrefix(chat, "https://t.me/"), "t.me/")
		}
	}
	var me struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	if err := t.call(ctx, token, "getMe", map[string]any{}, nil, &me); err != nil {
		return cr, id, err
	}
	var ch tgChat
	if err := t.call(ctx, token, "getChat", map[string]any{"chat_id": chat}, nil, &ch); err != nil {
		return cr, id, err
	}
	var member struct {
		Status          string `json:"status"`
		CanPostMessages bool   `json:"can_post_messages"`
	}
	if err := t.call(ctx, token, "getChatMember", map[string]any{"chat_id": ch.ID, "user_id": me.ID}, nil, &member); err != nil {
		return cr, id, err
	}
	switch {
	case member.Status == "creator":
	case member.Status == "administrator" && (ch.Type != "channel" || member.CanPostMessages):
	case member.Status == "administrator":
		return cr, id, Permanent("telegram: the bot @%s is an administrator of %s without the right to post messages; give it that right", me.Username, ch.Title)
	default:
		return cr, id, Permanent("telegram: the bot @%s is not an administrator of %s; add it as an administrator who may post", me.Username, ch.Title)
	}
	chatID := strconv.FormatInt(ch.ID, 10)
	cr = Credentials{Values: map[string]string{"bot_token": token, "chat_id": chatID, "bot": me.Username}}
	id = Identity{RemoteID: chatID, Name: ch.Title}
	if ch.Username != "" {
		id.Handle, id.URL = "@"+ch.Username, "https://t.me/"+ch.Username
	}
	return cr, id, nil
}

// Publish sends the variant in its mode: message (each part a message),
// photo (the first image with the text as caption), album (2–10 images or
// videos, the caption on the first) or rich (the whole article as a rich
// message with its images).
func (t *Telegram) Publish(ctx context.Context, r Request) (Published, error) {
	var out Published
	token := r.Credentials.Value("bot_token")
	chat := r.Credentials.Value("chat_id")
	if chat == "" {
		chat = r.Account.RemoteID
	}
	if token == "" || chat == "" {
		return out, &Failure{Expired: true, Message: "telegram: the channel has no bot token; connect it again"}
	}
	if len(r.Variant.Parts) == 0 {
		return out, Permanent("telegram: the post has no text")
	}
	silent := r.Variant.Field("silent") == "yes"
	parse := r.Variant.Field("parse_mode")
	if parse == "plain" {
		parse = ""
	}
	mode := r.Variant.Field("mode")
	if mode == "" {
		mode = "message"
	}
	done := func(step string, msg tgMessage) (Published, error) {
		if err := r.Save(step, strconv.FormatInt(msg.MessageID, 10)); err != nil {
			return out, err
		}
		return Published{RemoteID: strconv.FormatInt(msg.MessageID, 10), URL: t.postURL(r.Account, chat, msg.MessageID)}, nil
	}
	if v, ok := r.Done("message"); ok && mode != "message" {
		n, _ := strconv.ParseInt(v, 10, 64)
		return Published{RemoteID: v, URL: t.postURL(r.Account, chat, n)}, nil
	}
	switch mode {
	case "message":
		return t.messages(ctx, r, token, chat, parse, silent)
	case "photo":
		msg, err := t.photo(ctx, r, token, chat, parse, silent)
		if err != nil {
			return out, err
		}
		return done("message", msg)
	case "album":
		msg, err := t.album(ctx, r, token, chat, parse, silent)
		if err != nil {
			return out, err
		}
		return done("message", msg)
	case "rich":
		return t.rich(ctx, r, token, chat, parse, silent, done)
	}
	return out, Permanent("telegram: unknown message type %q", mode)
}

// messages sends each part as a message; a resumed run skips the parts
// already sent.
func (t *Telegram) messages(ctx context.Context, r Request, token, chat, parse string, silent bool) (Published, error) {
	var out Published
	for i, p := range r.Variant.Parts {
		step := "part:" + strconv.Itoa(i+1)
		if v, ok := r.Done(step); ok {
			if i == 0 {
				n, _ := strconv.ParseInt(v, 10, 64)
				out = Published{RemoteID: v, URL: t.postURL(r.Account, chat, n)}
			}
			continue
		}
		body := map[string]any{"chat_id": chat, "text": p.Text}
		if parse != "" {
			body["parse_mode"] = parse
		}
		switch r.Variant.Field("link_preview") {
		case "none":
			body["link_preview_options"] = map[string]any{"is_disabled": true}
		case "small":
			body["link_preview_options"] = map[string]any{"prefer_small_media": true}
		case "large":
			body["link_preview_options"] = map[string]any{"prefer_large_media": true}
		}
		if silent {
			body["disable_notification"] = true
		}
		var msg tgMessage
		if err := t.call(ctx, token, "sendMessage", body, nil, &msg); err != nil {
			return out, err
		}
		if err := r.Save(step, strconv.FormatInt(msg.MessageID, 10)); err != nil {
			return out, err
		}
		if i == 0 {
			out = Published{RemoteID: strconv.FormatInt(msg.MessageID, 10), URL: t.postURL(r.Account, chat, msg.MessageID)}
		}
	}
	return out, nil
}

// photo sends the first image of the first part with its text as caption.
func (t *Telegram) photo(ctx context.Context, r Request, token, chat, parse string, silent bool) (tgMessage, error) {
	var msg tgMessage
	first := r.Variant.Parts[0]
	if len(first.Media) == 0 {
		return msg, Permanent("telegram: a photo post needs an image")
	}
	md := first.Media[0]
	data, err := ReadAll(r.Media, md.SHA, 10<<20)
	if err != nil {
		return msg, err
	}
	fields := [][2]string{{"chat_id", chat}, {"caption", first.Text}}
	if parse != "" {
		fields = append(fields, [2]string{"parse_mode", parse})
	}
	if silent {
		fields = append(fields, [2]string{"disable_notification", "true"})
	}
	mp, err := newCMultipartBody(fields, []cFile{{Field: "photo", Name: cBaseName(cNameOr(md.Name, "photo")), Type: md.Type, Data: data}})
	if err != nil {
		return msg, err
	}
	err = t.call(ctx, token, "sendPhoto", nil, mp, &msg)
	return msg, err
}

// album sends the media of the first part as a media group, the caption on
// the first item, and returns the first message.
func (t *Telegram) album(ctx context.Context, r Request, token, chat, parse string, silent bool) (tgMessage, error) {
	first := r.Variant.Parts[0]
	if len(first.Media) < 2 || len(first.Media) > 10 {
		return tgMessage{}, Permanent("telegram: an album takes 2 to 10 images or videos, this one has %d", len(first.Media))
	}
	var media []map[string]any
	var files []cFile
	for i, md := range first.Media {
		max := int64(10 << 20)
		kind := "photo"
		if md.IsVideo() {
			kind, max = "video", 50<<20
		}
		data, err := ReadAll(r.Media, md.SHA, max)
		if err != nil {
			return tgMessage{}, err
		}
		field := "file" + strconv.Itoa(i)
		item := map[string]any{"type": kind, "media": "attach://" + field}
		if i == 0 && first.Text != "" {
			item["caption"] = first.Text
			if parse != "" {
				item["parse_mode"] = parse
			}
		}
		media = append(media, item)
		files = append(files, cFile{Field: field, Name: cBaseName(cNameOr(md.Name, field)), Type: md.Type, Data: data})
	}
	raw, _ := json.Marshal(media)
	fields := [][2]string{{"chat_id", chat}, {"media", string(raw)}}
	if silent {
		fields = append(fields, [2]string{"disable_notification", "true"})
	}
	mp, err := newCMultipartBody(fields, files)
	if err != nil {
		return tgMessage{}, err
	}
	var msgs []tgMessage
	if err := t.call(ctx, token, "sendMediaGroup", nil, mp, &msgs); err != nil {
		return tgMessage{}, err
	}
	if len(msgs) == 0 {
		return tgMessage{}, Permanent("telegram: the album was sent without messages in the answer")
	}
	return msgs[0], nil
}

var mdImage = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(\s+"[^"]*")?\)`)
var htmlImage = regexp.MustCompile(`<img\s+[^>]*src="([^"]+)"[^>]*>`)

// rich sends the whole text as a rich message: Markdown (or HTML with
// parse_mode HTML), the images it refers to by file name uploaded with it
// and referenced as tg://photo?id=….
func (t *Telegram) rich(ctx context.Context, r Request, token, chat, parse string, silent bool, done func(string, tgMessage) (Published, error)) (Published, error) {
	text := r.Variant.Text()
	byName := map[string]model.Media{}
	for _, p := range r.Variant.Parts {
		for _, md := range p.Media {
			if md.Name != "" {
				byName[md.Name] = md
			}
		}
	}
	ids := map[string]string{}
	var files []cFile
	var media []map[string]any
	attach := func(name string) (string, bool, error) {
		md, ok := byName[name]
		if !ok {
			return "", false, nil
		}
		if id, ok := ids[name]; ok {
			return id, true, nil
		}
		id := "m" + strconv.Itoa(len(ids)+1)
		kind, max := "photo", int64(10<<20)
		if md.IsVideo() {
			kind, max = "video", 50<<20
		}
		data, err := ReadAll(r.Media, md.SHA, max)
		if err != nil {
			return "", false, err
		}
		ids[name] = id
		files = append(files, cFile{Field: id, Name: cBaseName(name), Type: md.Type, Data: data})
		media = append(media, map[string]any{"id": id, "media": map[string]any{"type": kind, "media": "attach://" + id}})
		return id, true, nil
	}
	var ferr error
	link := func(name string) string {
		md := byName[name]
		kind := "photo"
		if md.IsVideo() {
			kind = "video"
		}
		return "tg://" + kind + "?id=" + ids[name]
	}
	if parse == "HTML" {
		text = htmlImage.ReplaceAllStringFunc(text, func(s string) string {
			m := htmlImage.FindStringSubmatch(s)
			if _, ok, err := attach(m[1]); err != nil || !ok {
				if err != nil {
					ferr = err
				}
				return s
			}
			return strings.Replace(s, `src="`+m[1]+`"`, `src="`+link(m[1])+`"`, 1)
		})
	} else {
		text = mdImage.ReplaceAllStringFunc(text, func(s string) string {
			m := mdImage.FindStringSubmatch(s)
			if _, ok, err := attach(m[2]); err != nil || !ok {
				if err != nil {
					ferr = err
				}
				return s
			}
			return "![" + m[1] + "](" + link(m[2]) + m[3] + ")"
		})
	}
	if ferr != nil {
		return Published{}, ferr
	}
	rm := map[string]any{}
	if parse == "HTML" {
		rm["html"] = text
	} else {
		rm["markdown"] = text
	}
	if len(media) > 0 {
		rm["media"] = media
	}
	var msg tgMessage
	if len(files) == 0 {
		body := map[string]any{"chat_id": chat, "rich_message": rm}
		if silent {
			body["disable_notification"] = true
		}
		if err := t.call(ctx, token, "sendRichMessage", body, nil, &msg); err != nil {
			return Published{}, err
		}
		return done("message", msg)
	}
	raw, _ := json.Marshal(rm)
	fields := [][2]string{{"chat_id", chat}, {"rich_message", string(raw)}}
	if silent {
		fields = append(fields, [2]string{"disable_notification", "true"})
	}
	mp, err := newCMultipartBody(fields, files)
	if err != nil {
		return Published{}, err
	}
	if err := t.call(ctx, token, "sendRichMessage", nil, mp, &msg); err != nil {
		return Published{}, err
	}
	return done("message", msg)
}

// postURL is the public link of a channel message: t.me/<username>/<id>
// for a public channel, t.me/c/<id>/<id> for a private one.
func (t *Telegram) postURL(a model.Account, chat string, id int64) string {
	user := strings.TrimPrefix(a.Handle, "@")
	if user == "" && strings.HasPrefix(chat, "@") {
		user = strings.TrimPrefix(chat, "@")
	}
	if user != "" {
		return fmt.Sprintf("https://t.me/%s/%d", user, id)
	}
	return fmt.Sprintf("https://t.me/c/%s/%d", strings.TrimPrefix(chat, "-100"), id)
}

type cMultipartBody struct {
	r     io.Reader
	ctype string
}

func newCMultipartBody(fields [][2]string, files []cFile) (*cMultipartBody, error) {
	r, ct, err := cMultipart(fields, files)
	if err != nil {
		return nil, err
	}
	return &cMultipartBody{r: r, ctype: ct}, nil
}

func cNameOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
