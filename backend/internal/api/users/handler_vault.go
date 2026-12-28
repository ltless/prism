package users

import (
	"log"
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/auth"
	"github.com/ltless/prism/internal/metrics"
)

func (h *Handler) SetVaultPin(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	var body struct {
		Pin string `json:"pin"`
	}
	if err := c.Bind(&body); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid body")
	}
	if len(body.Pin) < 4 {
		return echo.NewHTTPError(http.StatusBadRequest, "pin must be at least 4 characters")
	}
	if err := h.svc.SetVaultPin(c.Request().Context(), claims.UserID, body.Pin); err != nil {
		log.Printf("SetVaultPin error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	h.audit.Event(c.Request().Context(), claims.UserID, "vault_pin_set", claims.UserID, true, c.RealIP(), "")

	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) VerifyVaultPin(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	var body struct {
		Pin string `json:"pin"`
	}
	if err := c.Bind(&body); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid body")
	}
	if locked, retry := h.svc.VaultLocked(c.Request().Context(), claims.UserID); locked {
		metrics.Default.Inc("prism_vault_lockouts_total")
		c.Response().Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		h.audit.Event(c.Request().Context(), claims.UserID, "vault_pin_verify", claims.UserID, false, c.RealIP(), "locked out")
		return echo.NewHTTPError(http.StatusTooManyRequests, "too many failed attempts, try again later")
	}
	ok, err := h.svc.VerifyVaultPin(c.Request().Context(), claims.UserID, body.Pin)
	if err != nil {
		log.Printf("VerifyVaultPin error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	if !ok {
		metrics.Default.Inc("prism_vault_pin_failures_total")
		h.audit.Event(c.Request().Context(), claims.UserID, "vault_pin_verify", claims.UserID, false, c.RealIP(), "invalid pin")
		return echo.NewHTTPError(http.StatusUnauthorized, "invalid pin")
	}
	h.audit.Event(c.Request().Context(), claims.UserID, "vault_pin_verify", claims.UserID, true, c.RealIP(), "")
	// A successful unlock grants a short-lived read token so the vault page
	// can fetch media server-side without re-sending the PIN on every
	// request. The token lives in an HttpOnly cookie (vault_token).
	token, err := h.vaultMgr.Issue(claims.UserID)
	if err != nil {
		log.Printf("Issue vault token error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	h.vaultMgr.SetCookie(c, token)
	return c.JSON(http.StatusOK, map[string]bool{"valid": true})
}

// LockVault revokes the vault read token for this session, so the frontend can
// lock explicitly (tab hidden, idle timeout) instead of waiting for the TTL.
func (h *Handler) LockVault(c echo.Context) error {
	if _, err := auth.GetClaimsOrErr(c); err != nil {
		return err
	}
	h.vaultMgr.ClearCookie(c)
	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) DisableVaultPin(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	if err := h.svc.DisableVaultPin(c.Request().Context(), claims.UserID); err != nil {
		log.Printf("DisableVaultPin error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	h.audit.Event(c.Request().Context(), claims.UserID, "vault_pin_disable", claims.UserID, true, c.RealIP(), "")
	// Disabling the PIN must not leave a still-valid unlock token behind.
	h.vaultMgr.ClearCookie(c)
	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) GetVaultPinStatus(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	enabled, err := h.svc.GetVaultPinStatus(c.Request().Context(), claims.UserID)
	if err != nil {
		log.Printf("GetVaultPinStatus error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, map[string]bool{"enabled": enabled})
}
