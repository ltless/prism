package auth

import (
	"errors"
	"log"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/audit"
	"github.com/ltless/prism/internal/vault"
)

type Handler struct {
	service  *Service
	vaultMgr *vault.Manager
	audit    *audit.Recorder
}

func NewHandler(service *Service, vaultMgr *vault.Manager, auditRec *audit.Recorder) *Handler {
	return &Handler{service: service, vaultMgr: vaultMgr, audit: auditRec}
}

func (h *Handler) Login(c echo.Context) error {
	var req LoginRequest
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	resp, err := h.service.Login(&req)
	if err != nil {
		switch {
		case errors.Is(err, ErrValidation):
			return echo.NewHTTPError(http.StatusBadRequest, "invalid username or password")
		case errors.Is(err, ErrInvalidCredentials):
			return echo.NewHTTPError(http.StatusUnauthorized, "invalid credentials")
		default:
			log.Printf("Login internal error: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
		}
	}

	SetAuthCookie(c, resp.Token, 7*24*3600)
	h.audit.Event(c.Request().Context(), resp.UserID, "login", resp.Username, true, c.RealIP(), "")
	return c.JSON(http.StatusOK, resp)
}

// RegistrationConfig exposes only the public registration gate state so the
// frontend can hide the invite-code field when invites are disabled.
func (h *Handler) RegistrationConfig(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]bool{
		"require_invite": h.service.requireInvite,
	})
}

func (h *Handler) Register(c echo.Context) error {
	var req RegisterRequest
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	resp, err := h.service.Register(&req)
	if err != nil {
		switch {
		case errors.Is(err, ErrValidation):
			return echo.NewHTTPError(http.StatusBadRequest, "username must be 3-50 chars, password at least 8 chars")
		case errors.Is(err, ErrUsernameTaken):
			return echo.NewHTTPError(http.StatusConflict, "username already taken")
		case errors.Is(err, ErrInviteRequired):
			return echo.NewHTTPError(http.StatusBadRequest, "invite code required")
		case errors.Is(err, ErrInviteInvalid):
			return echo.NewHTTPError(http.StatusForbidden, "invalid invite code")
		default:
			log.Printf("Register internal error: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
		}
	}

	SetAuthCookie(c, resp.Token, 7*24*3600)
	h.audit.Event(c.Request().Context(), resp.UserID, "register", resp.Username, true, c.RealIP(), "")
	return c.JSON(http.StatusCreated, resp)
}

func (h *Handler) Logout(c echo.Context) error {
	ClearAuthCookie(c)
	h.vaultMgr.ClearCookie(c)
	// Logout is intentionally reachable without valid auth (so expired tokens
	// can still clear their cookies), so parse the token optionally here
	// instead of relying on claims set by the JWT middleware.
	if tokenStr := bearerOrCookieToken(c); tokenStr != "" {
		if claims, err := h.service.jwt.Validate(tokenStr); err == nil && claims != nil {
			h.audit.Event(c.Request().Context(), claims.UserID, "logout", claims.Username, true, c.RealIP(), "")
		}
	}
	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) ChangePassword(c echo.Context) error {
	claims, err := GetClaimsOrErr(c)
	if err != nil {
		return err
	}

	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	if err := h.service.ChangePassword(claims.UserID, req.OldPassword, req.NewPassword); err != nil {
		switch {
		case errors.Is(err, ErrValidation):
			return echo.NewHTTPError(http.StatusBadRequest, "invalid password")
		case errors.Is(err, ErrInvalidCredentials):
			return echo.NewHTTPError(http.StatusUnauthorized, "invalid password")
		default:
			log.Printf("ChangePassword internal error: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
		}
	}

	h.audit.Event(c.Request().Context(), claims.UserID, "change_password", claims.UserID, true, c.RealIP(), "")
	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) Me(c echo.Context) error {
	claims, err := GetClaimsOrErr(c)
	if err != nil {
		return err
	}

	user, err := h.service.Me(claims.UserID)
	if err != nil {
		log.Printf("Me error: %v", err)
		return echo.NewHTTPError(http.StatusNotFound, "user not found")
	}

	resp := map[string]interface{}{
		"id":                  user.ID,
		"username":            user.Username,
		"role":                user.Role,
		"has_completed_setup": user.HasCompletedSetup,
	}
	if user.Image.Valid {
		resp["image"] = user.Image.String
	} else {
		resp["image"] = nil
	}
	if user.CoverImage.Valid {
		resp["cover_image"] = user.CoverImage.String
	} else {
		resp["cover_image"] = nil
	}
	return c.JSON(http.StatusOK, resp)
}
