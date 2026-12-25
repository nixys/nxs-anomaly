package server

import (
	"encoding/xml"
	"html/template"
	"net/http"
	"time"
)

var statusTemplate = template.Must(template.New("status").Parse(`<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title><style>body{font:16px/1.6 system-ui;color:#192f45;background:#f3f6fa;max-width:740px;margin:6vh auto;padding:16px}article{background:white;border-radius:12px;padding:18px;margin:12px 0;border-left:5px solid #197075}article.outage{border-color:#bf352f}article.degraded,article.maintenance{border-color:#d28317}small{color:#5d7087}a{color:#096677}p{white-space:pre-wrap;overflow-wrap:anywhere}</style></head>
<body><h1>{{.Title}}</h1><a href="?rss=1">Подписаться на все обновления · RSS</a>
{{if .Component}} · <a href="?">Все компоненты</a>{{end}}
{{range .Items}}<article class="{{.State}}"><strong>{{.Component}} · {{.State}}</strong><p>{{.Description}}</p><small>{{.Date}} · <a href="?rss=1&amp;component={{.Component}}">RSS · {{.Component}}</a></small></article>{{else}}<p>Пока нет обновлений</p>{{end}}</body></html>`))

type feedItem struct {
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Date        string `xml:"pubDate"`
	ID          string `xml:"guid"`
	Component   string `xml:"-"`
	State       string `xml:"-"`
}
type channel struct {
	Title       string     `xml:"title"`
	Component   string     `xml:"-"`
	Description string     `xml:"description"`
	Link        string     `xml:"link"`
	Items       []feedItem `xml:"item"`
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
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	component := r.URL.Query().Get("component")
	rows, err := srv.eng.PublicStatus(r.Context(), r.PathValue("page"), component)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ch := channel{Component: component, Link: "https://" + r.Host + r.URL.Path, Description: "Service status"}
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
