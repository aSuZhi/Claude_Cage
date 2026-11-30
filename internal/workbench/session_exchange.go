package workbench

import (
	"github.com/Lee-xeo/Claude-Cage/internal/loopback"
	"net/http"
)

func (s *Server) exchangeSession(w http.ResponseWriter, r *http.Request) {
	var v struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &v) {
		return
	}
	audience := r.Header.Get(loopback.AudienceHeader)
	if len(v.Token) != 64 || (audience != loopback.Controller && audience != loopback.Native && audience != loopback.Remote) ||
		!equalSecret(r.Header.Get(loopback.ProofHeader), loopback.Proof(s.token, audience, v.Token)) {
		http.Error(w, "请通过 Cage 桌面应用打开工作台", http.StatusUnauthorized)
		return
	}
	scope, ok := s.tickets.redeemFor(v.Token, audience)
	if !ok {
		http.Error(w, "访问凭证无效，请从 Cage 应用重新打开。", http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: s.session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	switch scope {
	case ticketRemoteDesktop:
		http.SetCookie(w, &http.Cookie{Name: s.cookieName() + "-remote-desktop", Value: nativeSettingsProof(s.token, s.origin, "remote-desktop"), Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	case ticketTrustedView:
		http.SetCookie(w, &http.Cookie{Name: s.cookieName() + "-desktop", Value: nativeSettingsProof(s.token, s.origin, "desktop"), Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	jsonReply(w, map[string]bool{"ok": true})
}

func (s *Server) launchTicket(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token         string `json:"token"`
		RemoteDesktop bool   `json:"remote_desktop,omitempty"`
		TrustedView   bool   `json:"trusted_view,omitempty"`
		Audience      string `json:"audience,omitempty"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !equalSecret(input.Token, s.token) {
		http.Error(w, "Launcher refused", http.StatusUnauthorized)
		return
	}
	// Only the desktop entry hands its window the trusted-view proof. A
	// workload controller keeps that proof in launcher cookie jars.
	if input.TrustedView && (!(s.desktopEntry || s.clientOnly) || input.RemoteDesktop) {
		http.Error(w, "Launcher refused", http.StatusBadRequest)
		return
	}
	scope := ticketPlain
	switch {
	case input.RemoteDesktop:
		scope = ticketRemoteDesktop
	case input.TrustedView:
		scope = ticketTrustedView
	}
	audience := input.Audience
	if audience == "" {
		audience = loopback.Controller
	}
	if !(audience == loopback.Controller && scope == ticketPlain || audience == loopback.Native && scope == ticketTrustedView || audience == loopback.Remote && (scope == ticketRemoteDesktop || scope == ticketPlain)) {
		http.Error(w, "Launcher audience refused", http.StatusForbidden)
		return
	}
	ticket := s.tickets.issueFor(scope, audience)
	jsonReply(w, launchResponse{ConfigPath: s.configPath, ClientOnly: s.clientOnly, DesktopGateway: s.desktopEntry, SessionID: desktopSessionID(), URL: s.origin + "/?launch=" + randomToken()[:8] + "#" + ticket, Controller: s.identity})
}

func workbenchCSP(origin, host string) string {
	return "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; worker-src 'self' blob:; manifest-src 'self'; connect-src 'self' ws://" + host + "; img-src 'self' data: blob:; media-src 'self' blob:; font-src 'self'; object-src 'none'; frame-src " + origin + hostViewPrefix + "; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
}
