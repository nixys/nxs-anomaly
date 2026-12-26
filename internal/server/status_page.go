package server

import (
	"encoding/xml"
	"errors"
	"github.com/nixys/nxs-anomaly/internal/store"
	"html/template"
	"net/http"
	"time"
)

var statusTemplate = template.Must(template.New("status").Parse(`<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title><style>body{font:16px/1.6 system-ui;color:#192f45;background:#f3f6fa;max-width:740px;margin:6vh auto;padding:16px}article{background:white;border-radius:12px;padding:18px;margin:12px 0;border-left:5px solid #197075}article.outage{border-color:#bf352f}article.degraded,article.maintenance{border-color:#d28317}small{color:#5d7087}a{color:#096677}p{white-space:pre-wrap;overflow-wrap:anywhere}</style></head>
<body><h1>{{.Title}}</h1>
{{if .Reader.Email}}
<form method="post"><strong>{{.Reader.Email}}</strong>
<p>{{if .Reader.Component}}Подписка активна · {{.Filter}}{{else}}Нет активной подписки{{end}}</p>
<label>Компонент <input name="component" maxlength="128" placeholder="Все компоненты" value="{{.Filter}}"></label>
<button name="action" value="subscribe">Подписаться / обновить</button>
{{if .Reader.Component}}<button name="action" value="unsubscribe">Отписаться</button>{{end}}
<button name="action" value="logout">Выйти</button></form>
{{else}}
<form method="post"><label>Email для входа и подписки <input type="email" name="email" required autocomplete="email"></label>
<button name="action" value="request">Получить код</button>
<label>Код <input name="code" autocomplete="one-time-code"></label>
<button name="action" value="verify">Войти</button></form>
{{if .Requested}}<p>Если доступ разрешён, код придёт на почту. Введите адрес и код в течение 10 минут.</p>{{end}}
{{end}}
{{if not .Locked}}<a href="?rss=1">Подписаться на все обновления · RSS</a>
{{if .Component}} · <a href="?">Все компоненты</a>{{end}}
{{range .Items}}<article class="{{.State}}"><strong>{{.Component}} · {{.State}}</strong><p>{{.Description}}</p><small>{{.Date}} · <a href="?rss=1&amp;component={{.Component}}">RSS · {{.Component}}</a></small></article>{{else}}<p>Пока нет обновлений</p>{{end}}{{end}}</body></html>`))

type feedItem struct {
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Date        string `xml:"pubDate"`
	ID          string `xml:"guid"`
	Component   string `xml:"-"`
	State       string `xml:"-"`
}
type channel struct {
	Reader      store.StatusReader `xml:"-"`
	Filter      string             `xml:"-"`
	Locked      bool               `xml:"-"`
	Requested   bool               `xml:"-"`
	Title       string             `xml:"title"`
	Component   string             `xml:"-"`
	Description string             `xml:"description"`
	Link        string             `xml:"link"`
	Items       []feedItem         `xml:"item"`
}
type rss struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	Channel channel  `xml:"channel"`
}

func (srv *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'")
	component := r.URL.Query().Get("component")
	page := r.PathValue("page")
	var token string
	if c, err := r.Cookie("status_session"); err == nil {
		token = c.Value
	}
	requested := false
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil {
			http.Error(w, "Invalid form", http.StatusBadRequest)
			return
		}
		f := r.PostForm.Get
		action := f("action")
		session, err := srv.eng.StatusAction(r.Context(), page, action, f("email"), f("code"), f("component"), token)
		if err != nil {
			http.Error(w, "Проверьте адрес, код, сеанс и настройки SMTP", http.StatusBadRequest)
			return
		}
		if session != "" || action == "logout" {
			http.SetCookie(w, srv.statusCookie(page, session))
		}
		if action != "request" {
			w.Header().Set("Location", "?")
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		requested = true
	}
	rows, reader, err := srv.eng.ReadStatus(r.Context(), page, component, token)
	locked := errors.Is(err, store.ErrStatusLogin)
	if err != nil && !locked {
		http.NotFound(w, r)
		return
	}
	if locked && r.URL.Query().Get("rss") == "1" {
		http.Error(w, "Login required", http.StatusUnauthorized)
		return
	}
	ch := channel{Title: "Status Page", Locked: locked, Reader: reader, Requested: requested, Component: component, Link: "https://" + r.Host + r.URL.Path, Description: "Service status"}
	if reader.Component != nil {
		ch.Filter = *reader.Component
	} else {
		ch.Filter = component
	}
	for _, v := range rows {
		if v.ID == "" {
			ch.Title, _ = v.Data["title"].(string)
			continue
		}
		name, _ := v.Data["component"].(string)
		state, _ := v.Data["state"].(string)
		msg, _ := v.Data["message"].(string)
		ch.Items = append(ch.Items, feedItem{Title: name + " · " + state, Description: msg, Date: v.At.UTC().Format(time.RFC1123Z), ID: v.ID, Component: name, State: state})
	}
	if r.URL.Query().Get("rss") == "1" {
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		for i := range ch.Items {
			ch.Items[i].Description = template.HTMLEscapeString(ch.Items[i].Description)
		}
		_ = xml.NewEncoder(w).Encode(rss{Version: "2.0", Channel: ch})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = statusTemplate.Execute(w, ch)
}

// Status sessions use the operator cookie policy but never its name or scope.
func (srv *Server) statusCookie(page, token string) *http.Cookie {
	// #nosec G124 -- both helpers enforce HttpOnly, SameSite Strict and SessionCookieSecure (default true).
	cookie := srv.clearedSessionCookie()
	if token != "" {
		cookie = srv.sessionCookie(token, time.Now().Add(24*time.Hour))
	}
	cookie.Name = "status_session"
	cookie.Path = "/api/status/" + page
	return cookie
}
