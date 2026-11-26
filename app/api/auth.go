package api

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/SideCloudGroup/NLang/app/common"
	"github.com/SideCloudGroup/NLang/app/service"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const cookieName = "nlang_session"

type AuthHandler struct {
	auth    *service.AuthService
	limiter *rate.Limiter
	secure  bool
}

func NewAuthHandler(auth *service.AuthService) *AuthHandler {
	return &AuthHandler{auth: auth, limiter: rate.NewLimiter(1, 12), secure: os.Getenv("NLANG_COOKIE_SECURE") == "true"}
}

func bearer(r *http.Request) string {
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
		return fields[1]
	}
	return ""
}

func sessionToken(r *http.Request) string {
	if r.Header.Get("Authorization") != "" {
		return bearer(r)
	}
	if cookie, err := r.Cookie(cookieName); err == nil {
		return cookie.Value
	}
	return ""
}

func (h *AuthHandler) AuthorizeBearer(r *http.Request) bool {
	_, err := h.auth.User(r.Context(), bearer(r))
	return err == nil
}

func (h *AuthHandler) Require(c *gin.Context) {
	name, err := h.auth.User(c.Request.Context(), sessionToken(c.Request))
	if err != nil {
		authError(c, err)
		return
	}
	c.Set("username", name)
	c.Next()
}

func authError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSession):
		common.Fail(c, 401, 11001, err.Error())
	case errors.Is(err, service.ErrCredentials):
		common.Fail(c, 401, 11002, err.Error())
	case errors.Is(err, service.ErrPassword):
		common.Fail(c, 400, 11003, err.Error())
	case errors.Is(err, service.ErrUsername):
		common.Fail(c, 400, 11005, err.Error())
	case errors.Is(err, service.ErrAdminExists):
		common.Fail(c, 409, 11006, err.Error())
	case errors.Is(err, service.ErrAdminNotFound):
		common.Fail(c, 404, 11007, err.Error())
	case errors.Is(err, service.ErrLastAdmin):
		common.Fail(c, 409, 11008, err.Error())
	default:
		common.InternalError(c, err)
	}
}

func (h *AuthHandler) setCookie(c *gin.Context, token string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, Secure: h.secure || c.Request.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: age})
}

func (h *AuthHandler) signIn(c *gin.Context, issueToken bool) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !common.BindJSON(c, &input) {
		return
	}
	if !h.limiter.Allow() {
		c.Header("Retry-After", "1")
		common.Fail(c, 429, 11004, "登录请求过于频繁，请稍后重试")
		return
	}
	session, err := h.auth.Login(c.Request.Context(), input.Username, input.Password)
	if err != nil {
		authError(c, err)
		return
	}
	if issueToken {
		common.OK(c, gin.H{"token": session.Token, "expires_at": session.ExpiresAt})
		return
	}
	h.setCookie(c, session.Token, int(service.SessionLifetime.Seconds()))
	common.OK(c, gin.H{"username": session.Username})
}

func (h *AuthHandler) Login(c *gin.Context) { h.signIn(c, false) }
func (h *AuthHandler) Token(c *gin.Context) { h.signIn(c, true) }
func (h *AuthHandler) Session(c *gin.Context) {
	common.OK(c, gin.H{"username": c.GetString("username")})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	if err := h.auth.Logout(c.Request.Context(), sessionToken(c.Request)); err != nil {
		authError(c, err)
		return
	}
	h.setCookie(c, "", -1)
	common.OK(c, gin.H{})
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var input struct {
		Current string `json:"current_password"`
		Next    string `json:"new_password"`
	}
	if !common.BindJSON(c, &input) {
		return
	}
	if err := h.auth.ChangePassword(c.Request.Context(), c.GetString("username"), input.Current, input.Next); err != nil {
		authError(c, err)
		return
	}
	h.setCookie(c, "", -1)
	common.OK(c, gin.H{})
}

func (h *AuthHandler) ListAdmins(c *gin.Context) {
	admins, err := h.auth.ListAdmins(c.Request.Context())
	if err != nil {
		authError(c, err)
		return
	}
	common.OK(c, admins)
}

func (h *AuthHandler) CreateAdmin(c *gin.Context) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !common.BindJSON(c, &input) {
		return
	}
	if err := h.auth.CreateAdmin(c.Request.Context(), sessionToken(c.Request), input.Username, input.Password); err != nil {
		authError(c, err)
		return
	}
	common.Created(c, service.Admin{Username: input.Username})
}

func (h *AuthHandler) DeleteAdmin(c *gin.Context) {
	var input service.Admin
	if !common.BindJSON(c, &input) {
		return
	}
	if err := h.auth.DeleteAdmin(c.Request.Context(), sessionToken(c.Request), input.Username); err != nil {
		authError(c, err)
		return
	}
	if input.Username == c.GetString("username") {
		h.setCookie(c, "", -1)
	}
	common.OK(c, input)
}
