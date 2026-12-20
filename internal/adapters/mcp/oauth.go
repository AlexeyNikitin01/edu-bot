package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"bot/internal/application/catalog"
	"bot/internal/config"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	"golang.org/x/time/rate"
)

const (
	oauthResourcePath = "/.well-known/oauth-protected-resource"
	oauthMetadataPath = "/.well-known/oauth-authorization-server"
	oauthAuthorize    = "/oauth/authorize"
	oauthToken        = "/oauth/token"
	oauthCookieName   = "__Host-edu-mcp-login"
	oauthTokenPrefix  = "edu_oauth_"
)

type OAuth struct {
	cfg      config.MCPOAuth
	issuer   string
	resource string
	store    ports.MCPOAuthStore
	logins   *rate.Limiter
}

func NewOAuth(cfg config.MCPOAuth, endpoint *url.URL, store ports.MCPOAuthStore) *OAuth {
	return &OAuth{
		cfg: cfg, issuer: endpoint.Scheme + "://" + endpoint.Host, resource: endpoint.String(),
		store: store, logins: rate.NewLimiter(15, 60),
	}
}

func (o *OAuth) Handler(mcpHandler http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHandler)
	mux.HandleFunc("GET "+oauthResourcePath, o.protectedResource)
	mux.HandleFunc("GET "+oauthResourcePath+"/mcp", o.protectedResource)
	mux.HandleFunc("GET "+oauthMetadataPath, o.metadata)
	mux.HandleFunc("GET "+oauthAuthorize, o.authorize)
	mux.HandleFunc("POST "+oauthAuthorize, o.confirm)
	mux.HandleFunc("POST "+oauthToken, o.token)

	return mux
}

func (o *OAuth) PurgeExpired(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	for {
		purgeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_ = o.store.PurgeExpired(purgeCtx)

		cancel()

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (o *OAuth) Authenticate(ctx context.Context, token string) (learner.ID, error) {
	id, err := o.store.Authenticate(ctx, sha256.Sum256([]byte(token)), o.cfg.ClientID, o.resource)
	if errors.Is(err, ports.ErrMCPOAuthGrant) {
		return 0, catalog.ErrMCPUnauthorized
	}

	return id, err
}

func (o *OAuth) challenge() string {
	return `Bearer realm="edu-mcp", resource_metadata="` + o.issuer + oauthResourcePath + `/mcp", scope="` + ports.MCPOAuthScope + `"`
}

func (o *OAuth) protectedResource(w http.ResponseWriter, _ *http.Request) {
	writeOAuthJSON(w, http.StatusOK, map[string]any{
		"resource": o.resource, "authorization_servers": []string{o.issuer},
		"scopes_supported": []string{ports.MCPOAuthScope}, "bearer_methods_supported": []string{"header"},
	})
}

func (o *OAuth) metadata(w http.ResponseWriter, _ *http.Request) {
	writeOAuthJSON(w, http.StatusOK, map[string]any{
		"issuer": o.issuer, "authorization_response_iss_parameter_supported": true,
		"authorization_endpoint": o.issuer + oauthAuthorize, "token_endpoint": o.issuer + oauthToken,
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"}, "scopes_supported": []string{ports.MCPOAuthScope},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
	})
}

func (o *OAuth) authorize(w http.ResponseWriter, r *http.Request) {
	secureLoginPage(w)

	q := r.URL.Query()
	challenge := q.Get("code_challenge")
	state := q.Get("state")

	if q.Get("client_id") != o.cfg.ClientID || q.Get("redirect_uri") != o.cfg.RedirectURI ||
		q.Get("response_type") != "code" || q.Get("resource") != o.resource || !validOAuthScope(q.Get("scope")) ||
		q.Get("code_challenge_method") != "S256" || !validS256(challenge) || len(state) > 1024 {
		http.Error(w, "Недопустимый запрос авторизации.", http.StatusBadRequest)
		return
	}

	if !o.logins.Allow() {
		http.Error(w, "Слишком много запросов. Повторите вход позже.", http.StatusTooManyRequests)
		return
	}

	flow, browser := rand.Text(), rand.Text()

	err := o.store.Begin(r.Context(), ports.MCPOAuthFlow{
		Flow: sha256.Sum256([]byte(flow)), Browser: sha256.Sum256([]byte(browser)),
		Client: o.cfg.ClientID, Resource: o.resource, Redirect: o.cfg.RedirectURI, State: state, Challenge: challenge,
	})
	if err != nil {
		http.Error(w, "Вход временно недоступен.", http.StatusServiceUnavailable)
		return
	}

	http.SetCookie(w, loginCookie(browser, 600))
	renderLogin(w, o.telegramLink(flow), flow, false)
}

func (o *OAuth) confirm(w http.ResponseWriter, r *http.Request) {
	secureLoginPage(w)
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	origin := r.Header.Get("Origin")

	cookie, cookieErr := r.Cookie(oauthCookieName)
	if cookieErr != nil || (origin != "" && origin != o.issuer) || r.ParseForm() != nil {
		http.Error(w, "Начните вход заново из ChatGPT.", http.StatusBadRequest)
		return
	}

	flow := r.PostForm.Get("flow")

	approval := strings.TrimSpace(r.PostForm.Get("approval"))
	if flow == "" || len(flow) > 64 || approval == "" || len(approval) > 64 {
		http.Error(w, "Начните вход заново из ChatGPT.", http.StatusBadRequest)
		return
	}

	code := rand.Text()

	redirect, state, err := o.store.Confirm(r.Context(), sha256.Sum256([]byte(flow)), sha256.Sum256([]byte(cookie.Value)),
		sha256.Sum256([]byte(approval)), sha256.Sum256([]byte(code)))
	if errors.Is(err, ports.ErrMCPOAuthGrant) {
		renderLogin(w, o.telegramLink(flow), flow, true)
		return
	}

	if err != nil {
		http.Error(w, "Вход временно недоступен.", http.StatusServiceUnavailable)
		return
	}

	// The callback comes from the registered client, checked again before redirecting.
	if redirect != o.cfg.RedirectURI {
		http.Error(w, "Начните вход заново из ChatGPT.", http.StatusBadRequest)
		return
	}

	q := url.Values{"code": {code}, "iss": {o.issuer}}
	if state != "" {
		q.Set("state", state)
	}

	http.SetCookie(w, loginCookie("", -1))
	http.Redirect(w, r, redirect+"?"+q.Encode(), http.StatusSeeOther)
}

func (o *OAuth) telegramLink(flow string) string {
	return "https://t.me/" + o.cfg.BotUsername + "?start=" + url.QueryEscape(ports.MCPOAuthTelegramPrefix+flow)
}

func loginCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: oauthCookieName, Value: value, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

func secureLoginPage(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self' https://chatgpt.com; frame-ancestors 'none'; base-uri 'none'")
}

var loginTemplate = template.Must(template.New("mcp login").Parse(`<!doctype html>
<html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>TimeClickEducationBot · Вход из ChatGPT</title>
<main><h1>Подключение Telegram к ChatGPT</h1>
<p>ChatGPT получит доступ к чтению, созданию, изменению и удалению ваших вопросов и задач в боте.</p>
{{if .Retry}}<p role="alert">Код неверный или срок входа истёк. Проверьте код или начните вход заново из ChatGPT.</p>{{end}}
<p><a href="{{.Link}}" target="_blank" rel="noopener noreferrer">Получить код в Telegram</a></p>
<form method="post" action="/oauth/authorize">
<input type="hidden" name="flow" value="{{.Flow}}">
<label for="approval">Код из личного чата с ботом</label>
<input id="approval" name="approval" type="text" autocomplete="one-time-code" spellcheck="false" maxlength="64" required>
<button type="submit">Разрешить доступ</button>
</form></main></html>`))

func renderLogin(w http.ResponseWriter, link, flow string, retry bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if retry {
		w.WriteHeader(http.StatusBadRequest)
	}

	_ = loginTemplate.Execute(w, struct {
		Link, Flow string
		Retry      bool
	}{link, flow, retry})
}

func (o *OAuth) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request")
		return
	}

	form := r.PostForm

	client, secret := form.Get("client_id"), form.Get("client_secret")
	if r.Header.Get("Authorization") != "" {
		var ok bool

		client, secret, ok = oauthBasic(r)
		if !ok || form.Has("client_id") || form.Has("client_secret") {
			oauthError(w, http.StatusBadRequest, "invalid_request")
			return
		}
	}

	if client != o.cfg.ClientID || subtle.ConstantTimeCompare([]byte(secret), []byte(o.cfg.ClientSecret)) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="edu-mcp"`)
		oauthError(w, http.StatusUnauthorized, "invalid_client")

		return
	}

	if !validOAuthScope(form.Get("scope")) {
		oauthError(w, http.StatusBadRequest, "invalid_scope")
		return
	}

	access, refresh := oauthTokenPrefix+rand.Text(), rand.Text()
	tokens := ports.MCPOAuthTokens{Access: sha256.Sum256([]byte(access)), Refresh: sha256.Sum256([]byte(refresh))}

	err := o.exchangeOrRefresh(r.Context(), form, tokens)
	switch {
	case errors.Is(err, errOAuthResource):
		oauthError(w, http.StatusBadRequest, "invalid_target")
	case errors.Is(err, errOAuthGrantType):
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type")
	case errors.Is(err, ports.ErrMCPOAuthGrant):
		oauthError(w, http.StatusBadRequest, "invalid_grant")
	case err != nil:
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
	default:
		writeOAuthJSON(w, http.StatusOK, map[string]any{
			"access_token": access, "refresh_token": refresh, "token_type": "Bearer",
			"expires_in": int(ports.MCPOAuthAccessTTL.Seconds()), "scope": ports.MCPOAuthScope,
		})
	}
}

var (
	errOAuthResource  = errors.New("invalid OAuth resource")
	errOAuthGrantType = errors.New("unsupported OAuth grant")
)

func (o *OAuth) exchangeOrRefresh(ctx context.Context, form url.Values, tokens ports.MCPOAuthTokens) error {
	resource := form.Get("resource")
	switch form.Get("grant_type") {
	case "authorization_code":
		if resource != o.resource {
			return errOAuthResource
		}

		verifier := form.Get("code_verifier")
		if !pkceVerifier.MatchString(verifier) || form.Get("redirect_uri") != o.cfg.RedirectURI || form.Get("code") == "" {
			return ports.ErrMCPOAuthGrant
		}

		digest := sha256.Sum256([]byte(verifier))

		return o.store.Exchange(ctx, sha256.Sum256([]byte(form.Get("code"))), ports.MCPOAuthFlow{
			Client: o.cfg.ClientID, Resource: resource, Redirect: o.cfg.RedirectURI, Challenge: base64.RawURLEncoding.EncodeToString(digest[:]),
		}, tokens)
	case "refresh_token":
		// The stored grant stays bound to its original resource when refresh omits it.
		if resource != "" && resource != o.resource {
			return errOAuthResource
		}

		return o.store.Refresh(ctx, sha256.Sum256([]byte(form.Get("refresh_token"))), o.cfg.ClientID, o.resource, tokens)
	default:
		return errOAuthGrantType
	}
}

func oauthBasic(r *http.Request) (string, string, bool) {
	client, secret, ok := r.BasicAuth()
	if !ok {
		return "", "", false
	}

	client, clientErr := url.QueryUnescape(client)
	secret, secretErr := url.QueryUnescape(secret)

	return client, secret, clientErr == nil && secretErr == nil
}

func validS256(challenge string) bool {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(challenge)
	return err == nil && len(raw) == sha256.Size && len(challenge) == 43
}

var pkceVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func validOAuthScope(scope string) bool { return scope == "" || scope == ports.MCPOAuthScope }

func oauthError(w http.ResponseWriter, status int, code string) {
	writeOAuthJSON(w, status, map[string]string{"error": code})
}

func writeOAuthJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
