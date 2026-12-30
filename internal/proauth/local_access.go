package proauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
)

const LocalAccessMethod = "local_access"

type localAccess struct {
	port      string
	token     string
	principal Principal
}

func isLoopbackHost(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

// EnableLocalAccess is called before the admin HTTP listener starts.
func (s *Service) EnableLocalAccess(ctx context.Context, host string, port int) error {
	if !isLoopbackHost(host) || port <= 0 {
		return nil
	}
	var policy loginPolicy
	if err := s.db.WithContext(ctx).Where("id = 1").Find(&policy).Error; err != nil {
		return err
	}
	token, err := newRawToken()
	if policy.Required {
		token = ""
	}
	if err != nil {
		return err
	}
	user, err := s.ensureBootstrapUser(ctx)
	if err != nil {
		return err
	}
	s.localAccess = &localAccess{
		port: strconv.Itoa(port), token: token,
		principal: Principal{
			UserID: &user.ID, Name: "Local Cavitate", Scopes: []string{"pro:admin"},
			Roles: []string{"admin"}, AuthMethod: LocalAccessMethod, IsBootstrap: true,
		},
	}
	return nil
}

func (s *Service) LocalAccessEnabled() bool {
	return !s.LoginRequired()
}

func (a *localAccess) allows(r *http.Request, requireOrigin bool) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() {
		return false
	}
	listener, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || !listener.IP.IsLoopback() || strconv.Itoa(listener.Port) != a.port {
		return false
	}
	scheme, defaultPort := "http", "80"
	if r.TLS != nil {
		scheme, defaultPort = "https", "443"
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = r.Host, defaultPort
	}
	if port != a.port || !isLoopbackHost(host) {
		return false
	}
	for name := range r.Header {
		name = strings.ToLower(name)
		if name == "forwarded" || name == "x-real-ip" || strings.HasPrefix(name, "x-forwarded-") {
			return false
		}
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	origin := r.Header.Get("Origin")
	return origin == scheme+"://"+r.Host || (!requireOrigin && origin == "")
}

func (s *Service) LocalAccessToken(r *http.Request) string {
	s.accessMu.RLock()
	defer s.accessMu.RUnlock()
	if s.localAccess != nil && s.localAccess.token != "" && s.localAccess.allows(r, true) {
		return s.localAccess.token
	}
	return ""
}

func (s *Service) authenticateRequest(r *http.Request) (*Principal, error) {
	token := bearerTokenFromRequest(r)
	s.accessMu.RLock()
	defer s.accessMu.RUnlock()
	if s.localAccess != nil && s.localAccess.token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.localAccess.token)) == 1 {
		if !s.localAccess.allows(r, false) {
			return nil, errors.New("local access requires a direct loopback request")
		}
		principal := s.localAccess.principal
		return &principal, nil
	}
	return s.AuthenticateBearer(r.Context(), token)
}

type loginPolicy struct {
	ID       uint
	Required bool
}

func (s *Service) LoginRequired() bool {
	if s == nil {
		return true
	}
	s.accessMu.RLock()
	defer s.accessMu.RUnlock()
	return s.localAccess == nil || s.localAccess.token == ""
}

func (s *Service) CanConfigureLogin(r *http.Request) bool {
	return s.localAccess != nil && s.localAccess.allows(r, false)
}

func (s *Service) activeAdmins(ctx context.Context, exclude uint) (int64, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&ProUser{}).
		Joins("JOIN pro_user_roles ur ON ur.user_id = pro_users.id JOIN pro_roles roles ON roles.id = ur.role_id").
		Where("roles.name = ? AND pro_users.id <> ? AND auth_provider = ? AND disabled_at IS NULL AND trim(email) <> '' AND password_hash <> ''", "admin", exclude, "local").Count(&n).Error
	return n, err
}

func (s *Service) guardLastAdmin(ctx context.Context, id uint) error {
	if s.localAccess != nil && s.localAccess.token != "" {
		return nil
	}
	n, err := s.activeAdmins(ctx, id)
	if err != nil || n > 0 {
		return err
	}
	n, err = s.activeAdmins(ctx, 0)
	if n > 0 {
		return errors.New("cannot remove the last active local administrator")
	}
	return err
}

func (s *Service) SetLoginRequired(ctx context.Context, required bool) error {
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	if s.localAccess == nil {
		return errors.New("login is enforced")
	}
	if required == (s.localAccess.token == "") {
		return nil
	}
	var token string
	if required {
		n, err := s.activeAdmins(ctx, 0)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("create an active local administrator with a password first")
		}
	} else {
		var err error
		token, err = newRawToken()
		if err != nil {
			return err
		}
	}
	if err := s.db.WithContext(ctx).Save(&loginPolicy{ID: 1, Required: required}).Error; err != nil {
		return err
	}
	s.localAccess.token = token
	return nil
}
