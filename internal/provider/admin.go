package provider

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/auth"
	"github.com/basilyes/friends_network/internal/ids"
)

const sessionCookie = "friendsnet_session"

func decodeJSON(s string, v any) error {
	if s == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), v)
}

func (s *Server) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/login", s.handleLogin)
	mux.HandleFunc("/logout", s.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			_ = s.svc.store.RevokeSession(r.Context(), c.Value)
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}))
	mux.HandleFunc("/", s.requireAdmin(s.handleDashboard))
	mux.HandleFunc("/networks", s.requireAdmin(s.handleNetworks))
	mux.HandleFunc("/networks/delete", s.requireAdmin(s.handleNetworkDelete))
	mux.HandleFunc("/invites", s.requireAdmin(s.handleInvites))
	mux.HandleFunc("/invites/revoke", s.requireAdmin(s.handleInviteRevoke))
	mux.HandleFunc("/hosts/revoke", s.requireAdmin(s.handleHostRevoke))
	mux.HandleFunc("/hosts/groups", s.requireAdmin(s.handleHostGroups))
	mux.HandleFunc("/cas/rotate", s.requireAdmin(s.handleCARotate))
	mux.HandleFunc("/cas/retire", s.requireAdmin(s.handleCARetire))
	mux.HandleFunc("/lighthouses/revoke", s.requireAdmin(s.handleLighthouseRevoke))
	mux.HandleFunc("/audit", s.requireAdmin(s.handleAudit))
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		render(w, 200, loginPage, map[string]any{})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	ip := r.RemoteAddr
	if h, _, err := splitHostPort(r.RemoteAddr); err == nil {
		ip = h
	}
	if !s.lim.allow("login:"+ip, 10, time.Minute) {
		http.Error(w, "too many login attempts", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", 400)
		return
	}
	password := r.Form.Get("password")
	code := r.Form.Get("totp")
	rec := s.svc.provider
	ok := auth.VerifyPassword(rec.AdminPasswordHash, password) && auth.ValidateTOTP(rec.AdminTOTPSecret, code, time.Now())
	if !ok {
		_ = s.svc.store.Audit(r.Context(), "admin", "admin.login", s.svc.provider.ID, map[string]any{"result": "denied", "ip": ip})
		render(w, 401, loginPage, map[string]any{"Error": "invalid password or code"})
		return
	}
	id := ids.New("sess")
	now := time.Now()
	if err := s.svc.store.CreateSession(r.Context(), Session{ID: id, ProviderID: rec.ID, CreatedAt: now, ExpiresAt: now.Add(12 * time.Hour)}); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	_ = s.svc.store.Audit(r.Context(), "admin", "admin.login", rec.ID, map[string]any{"result": "ok", "ip": ip})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if _, err := s.svc.store.GetSession(r.Context(), c.Value); err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

type dashboardData struct {
	Networks    []Network
	Lighthouses []LighthouseRecord
	Hosts       []hostView
	Invites     []Invite
	Error       string
	Message     string
	InviteURL   string
}

type hostView struct {
	Host
	Warning bool
	GroupsS string
}

func (s *Server) dashboardData(r *http.Request) (*dashboardData, error) {
	ctx := r.Context()
	networks, err := s.svc.store.ListNetworks(ctx)
	if err != nil {
		return nil, err
	}
	lhs, err := s.svc.store.ListLighthouses(ctx, "")
	if err != nil {
		return nil, err
	}
	hosts, err := s.svc.store.ListHosts(ctx, "")
	if err != nil {
		return nil, err
	}
	var hv []hostView
	for _, h := range hosts {
		hv = append(hv, hostView{Host: h, Warning: s.svc.ExpiryWarning(h.CertNotAfter), GroupsS: strings.Join(h.Groups, ",")})
	}
	d := &dashboardData{Networks: networks, Lighthouses: lhs, Hosts: hv}
	d.Message = r.URL.Query().Get("message")
	d.Error = r.URL.Query().Get("error")
	d.InviteURL = r.URL.Query().Get("invite")
	return d, nil
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	d, err := s.dashboardData(r)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	render(w, 200, dashboardPage, d)
}

func (s *Server) handleNetworks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	r.ParseForm()
	name := r.Form.Get("name")
	groups := splitCSV(r.Form.Get("groups"))
	_, err := s.svc.CreateNetwork(r.Context(), name, groups)
	if err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	redirectMsg(w, r, "network created", "")
}

func (s *Server) handleNetworkDelete(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	id := r.Form.Get("id")
	if err := s.svc.store.DeleteNetwork(r.Context(), id); err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	_ = s.svc.store.Audit(r.Context(), "admin", "network.delete", id, nil)
	redirectMsg(w, r, "network deleted", "")
}

func (s *Server) handleInvites(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		net := r.URL.Query().Get("network")
		invs, err := s.svc.ListInvites(r.Context(), net)
		if err != nil {
			redirectMsg(w, r, "", err.Error())
			return
		}
		render(w, 200, invitesPage, map[string]any{"Invites": invs, "Network": net})
		return
	}
	r.ParseForm()
	net := r.Form.Get("network")
	days := parseIntDefault(r.Form.Get("days"), 7)
	res, err := s.svc.CreateInvite(r.Context(), net, time.Duration(days)*24*time.Hour, r.Form.Get("name"), splitCSV(r.Form.Get("groups")), nil)
	if err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	redirectInvite(w, r, res.URL)
}

func (s *Server) handleInviteRevoke(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if err := s.svc.RevokeInvite(r.Context(), r.Form.Get("id")); err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	redirectMsg(w, r, "invite revoked", "")
}

func (s *Server) handleHostRevoke(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if err := s.svc.RevokeHost(r.Context(), r.Form.Get("id")); err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	redirectMsg(w, r, "host revoked", "")
}

func (s *Server) handleHostGroups(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if _, err := s.svc.SetHostGroups(r.Context(), r.Form.Get("id"), splitCSV(r.Form.Get("groups"))); err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	redirectMsg(w, r, "groups updated and certificate reissued", "")
}

func (s *Server) handleCARotate(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if _, err := s.svc.RotateCA(r.Context(), r.Form.Get("network")); err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	redirectMsg(w, r, "CA rotated; trust bundle now contains both CAs", "")
}

func (s *Server) handleCARetire(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if err := s.svc.RetireCA(r.Context(), r.Form.Get("network")); err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	redirectMsg(w, r, "predecessor CA retired", "")
}

func (s *Server) handleLighthouseRevoke(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if err := s.svc.RemoveLighthouse(r.Context(), r.Form.Get("id")); err != nil {
		redirectMsg(w, r, "", err.Error())
		return
	}
	redirectMsg(w, r, "lighthouse revoked", "")
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	entries, err := s.svc.store.ListAudit(r.Context(), 200)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	render(w, 200, auditPage, map[string]any{"Entries": entries})
}

func redirectMsg(w http.ResponseWriter, r *http.Request, msg, errMsg string) {
	q := ""
	if msg != "" {
		q = "?message=" + template.URLQueryEscaper(msg)
	}
	if errMsg != "" {
		sep := "?"
		if q != "" {
			sep = "&"
		}
		q += sep + "error=" + template.URLQueryEscaper(errMsg)
	}
	http.Redirect(w, r, "/"+q, http.StatusSeeOther)
}

func redirectInvite(w http.ResponseWriter, r *http.Request, link string) {
	q := "?invite=" + template.URLQueryEscaper(link)
	http.Redirect(w, r, "/"+q, http.StatusSeeOther)
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseIntDefault(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func splitHostPort(s string) (string, string, error) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return "", "", fmt.Errorf("no port")
	}
	return s[:i], s[i+1:], nil
}

func render(w http.ResponseWriter, status int, t *template.Template, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = t.Execute(w, data)
}

var loginPage = template.Must(template.New("login").Parse(`<!doctype html>
<html><head><title>friendsnet login</title><style>body{font-family:system-ui;max-width:28rem;margin:4rem auto}label{display:block;margin:1rem 0 .25rem}input{width:100%;padding:.5rem}button{margin-top:1rem;padding:.5rem 1rem}</style></head>
<body><h1>friendsnet provider</h1>{{if .Error}}<p style="color:#b00">{{.Error}}</p>{{end}}
<form method="post"><label>Password</label><input type="password" name="password" autofocus><label>TOTP code</label><input name="totp" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}"><button type="submit">Sign in</button></form></body></html>`))

var dashboardPage = template.Must(template.New("dashboard").Parse(`<!doctype html>
<html><head><title>friendsnet provider</title><style>body{font-family:system-ui;margin:2rem}table{border-collapse:collapse;margin:1rem 0}td,th{border:1px solid #ccc;padding:.35rem .6rem;text-align:left}code{background:#eee;padding:.1rem .25rem}form.inline{display:inline}section{margin:2rem 0}</style></head>
<body><h1>friendsnet provider</h1>
{{if .Message}}<p style="color:#070">{{.Message}}</p>{{end}}{{if .Error}}<p style="color:#b00">{{.Error}}</p>{{end}}
{{if .InviteURL}}<p>Invite link: <code style="word-break:break-all">{{.InviteURL}}</code></p>{{end}}
<p><a href="/audit">Audit log</a> · <a href="/logout">Sign out</a></p>
<section><h2>Networks</h2><table><tr><th>Name</th><th>IPv6</th><th>IPv4</th><th>Groups</th><th>Revision</th><th></th></tr>
{{range .Networks}}<tr><td>{{.Name}}</td><td>{{.PrefixV6}}</td><td>{{.PrefixV4}}</td><td>{{range .Groups}}{{.}} {{end}}</td><td>{{.Revision}}</td>
<td><form class="inline" method="post" action="/networks/delete"><input type="hidden" name="id" value="{{.ID}}"><button>Delete</button></form>
<form class="inline" method="post" action="/cas/rotate"><input type="hidden" name="network" value="{{.Name}}"><button>Rotate CA</button></form>
<form class="inline" method="post" action="/cas/retire"><input type="hidden" name="network" value="{{.Name}}"><button>Retire old CA</button></form></td></tr>{{end}}
</table>
<form method="post" action="/networks"><input name="name" placeholder="network name" required> <input name="groups" placeholder="groups (comma separated)"> <button>Create network</button></form>
</section>
<section><h2>Invites</h2>
<form method="post" action="/invites"><input name="network" placeholder="network" required> <input name="name" placeholder="proposed host name"> <input name="groups" placeholder="groups"> <input name="days" value="7" size="3"> <button>Create invite</button></form>
<p><a href="/invites?network=">View invites</a></p></section>
<section><h2>Hosts</h2><table><tr><th>Name</th><th>Network</th><th>Groups</th><th>Addresses</th><th>Expiry</th><th>Last seen</th><th>Status</th><th></th></tr>
{{range .Hosts}}<tr><td>{{.Name}}</td><td>{{.NetworkID}}</td><td>{{.GroupsS}}</td><td>{{range .Addresses}}{{.}} {{end}}</td>
<td>{{.CertNotAfter.Format "2006-01-02"}}{{if .Warning}} ⚠{{end}}</td><td>{{.LastSeen.Format "2006-01-02 15:04"}}</td>
<td>{{if .RevokedAt}}revoked{{else}}active{{end}}</td>
<td><form class="inline" method="post" action="/hosts/revoke"><input type="hidden" name="id" value="{{.ID}}"><button>Revoke</button></form>
<form class="inline" method="post" action="/hosts/groups"><input type="hidden" name="id" value="{{.ID}}"><input name="groups" value="{{.GroupsS}}" size="10"><button>Set groups</button></form></td></tr>{{end}}
</table></section>
<section><h2>Lighthouses</h2><table><tr><th>ID</th><th>Network</th><th>Transfer endpoint</th><th>Underlay</th><th>Status</th><th></th></tr>
{{range .Lighthouses}}<tr><td>{{.ID}}</td><td>{{.NetworkID}}</td><td>{{.TransferAddress}}</td><td>{{.UnderlayAddress}}</td><td>{{.Status}}</td>
<td><form class="inline" method="post" action="/lighthouses/revoke"><input type="hidden" name="id" value="{{.ID}}"><button>Revoke</button></form></td></tr>{{end}}
</table></section>
</body></html>`))

var invitesPage = template.Must(template.New("invites").Parse(`<!doctype html>
<html><head><title>invites</title><style>body{font-family:system-ui;margin:2rem}table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:.35rem .6rem}</style></head>
<body><h1>Invites for {{.Network}}</h1><table><tr><th>ID</th><th>Expires</th><th>Used</th><th>Revoked</th><th></th></tr>
{{range .Invites}}<tr><td>{{.ID}}</td><td>{{.ExpiresAt.Format "2006-01-02 15:04"}}</td><td>{{if .UsedAt}}yes{{else}}no{{end}}</td><td>{{if .RevokedAt}}yes{{else}}no{{end}}</td>
<td><form method="post" action="/invites/revoke"><input type="hidden" name="id" value="{{.ID}}"><button>Revoke</button></form></td></tr>{{end}}</table>
<p><a href="/">Back</a></p></body></html>`))

var auditPage = template.Must(template.New("audit").Parse(`<!doctype html>
<html><head><title>audit</title><style>body{font-family:system-ui;margin:2rem}table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:.35rem .6rem}</style></head>
<body><h1>Audit log</h1><table><tr><th>Time</th><th>Actor</th><th>Action</th><th>Target</th><th>Details</th></tr>
{{range .Entries}}<tr><td>{{.At.Format "2006-01-02 15:04:05"}}</td><td>{{.Actor}}</td><td>{{.Action}}</td><td>{{.Target}}</td><td>{{.Details}}</td></tr>{{end}}</table>
<p><a href="/">Back</a></p></body></html>`))
