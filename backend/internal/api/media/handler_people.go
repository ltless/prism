package media

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
)

func (h *Handler) PeopleList(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	page, _ := strconv.Atoi(c.QueryParam("page"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	resp, err := h.svc.ListPeoplePaged(c.Request().Context(), claims.UserID, h.vaultMgr.Unlocked(c, claims.UserID), page, limit)
	if err != nil {
		log.Printf("PeopleList error: %v", err)
		return internalError("PeopleList", err)
	}
	return c.JSON(http.StatusOK, resp)
}

func (h *Handler) PersonGet(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	page, _ := strconv.Atoi(c.QueryParam("page"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	detail, err := h.svc.GetPersonPaged(c.Request().Context(), claims.UserID, c.Param("id"), h.vaultMgr.Unlocked(c, claims.UserID), page, limit)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonGet error: %v", err)
		return internalError("PersonGet", err)
	}
	return c.JSON(http.StatusOK, detail)
}

type personRenameBody struct {
	Name *string `json:"name"`
}

func (h *Handler) PersonRename(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	var body personRenameBody
	if err := c.Bind(&body); err != nil || body.Name == nil {
		return echo.NewHTTPError(http.StatusBadRequest, "name is required")
	}
	err = h.svc.RenamePerson(c.Request().Context(), claims.UserID, c.Param("id"), *body.Name)
	if errors.Is(err, ErrInvalidPersonName) {
		return echo.NewHTTPError(http.StatusBadRequest, "name must be 80 characters or fewer")
	}
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonRename error: %v", err)
		return internalError("PersonRename", err)
	}
	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

// PersonMergeCandidates ranks other visible people by centroid similarity so
// the merge dialog can suggest likely duplicates first.
func (h *Handler) PersonMergeCandidates(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	items, err := h.svc.MergeCandidates(c.Request().Context(), claims.UserID, c.Param("id"), h.vaultMgr.Unlocked(c, claims.UserID), limit)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonMergeCandidates error: %v", err)
		return internalError("PersonMergeCandidates", err)
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items})
}

type personMoveMediaBody struct {
	MediaID  string `json:"media_id"`
	TargetID string `json:"target_id"`
}

// PersonMoveMedia moves a photo's faces from one person to another existing person.
func (h *Handler) PersonMoveMedia(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	var body personMoveMediaBody
	if err := c.Bind(&body); err != nil || body.MediaID == "" || body.TargetID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "media_id and target_id are required")
	}
	sourceID := c.Param("id")
	if sourceID == body.TargetID {
		return echo.NewHTTPError(http.StatusBadRequest, "target_id must differ from the source person")
	}
	sourceDeleted, err := h.svc.MovePersonMedia(c.Request().Context(), claims.UserID, sourceID, body.MediaID, body.TargetID)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if errors.Is(err, ErrFaceNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "face not found")
	}
	if err != nil {
		log.Printf("PersonMoveMedia error: %v", err)
		return internalError("PersonMoveMedia", err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":       true,
		"sourceDeleted": sourceDeleted,
		"targetId":      body.TargetID,
	})
}

type personMergeBody struct {
	SourceID string `json:"source_id"`
	TargetID string `json:"target_id"`
}

func (h *Handler) PersonMerge(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	var body personMergeBody
	if err := c.Bind(&body); err != nil || body.SourceID == "" || body.TargetID == "" || body.SourceID == body.TargetID {
		return echo.NewHTTPError(http.StatusBadRequest, "source_id and target_id must be different non-empty ids")
	}
	err = h.svc.MergePeople(c.Request().Context(), claims.UserID, body.SourceID, body.TargetID)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonMerge error: %v", err)
		return internalError("PersonMerge", err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "targetId": body.TargetID})
}

type personMediaBody struct {
	MediaID string `json:"media_id"`
}

func (h *Handler) PersonSplit(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	var body personMediaBody
	if err := c.Bind(&body); err != nil || body.MediaID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "media_id is required")
	}
	res, err := h.svc.SplitPersonMedia(c.Request().Context(), claims.UserID, c.Param("id"), body.MediaID)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if errors.Is(err, ErrFaceNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "face not found")
	}
	if err != nil {
		log.Printf("PersonSplit error: %v", err)
		return internalError("PersonSplit", err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":       true,
		"personId":      res.PersonID,
		"sourceDeleted": res.SourceDeleted,
	})
}

func (h *Handler) PersonRemove(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	var body personMediaBody
	if err := c.Bind(&body); err != nil || body.MediaID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "media_id is required")
	}
	sourceDeleted, err := h.svc.RemovePersonMedia(c.Request().Context(), claims.UserID, c.Param("id"), body.MediaID)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if errors.Is(err, ErrFaceNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "face not found")
	}
	if err != nil {
		log.Printf("PersonRemove error: %v", err)
		return internalError("PersonRemove", err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":       true,
		"sourceDeleted": sourceDeleted,
	})
}

func (h *Handler) PersonRecluster(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	if err := h.svc.ReclusterPeople(c.Request().Context(), claims.UserID); err != nil {
		log.Printf("PersonRecluster error: %v", err)
		return internalError("PersonRecluster", err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *Handler) PersonDelete(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	err = h.svc.DeletePerson(c.Request().Context(), claims.UserID, c.Param("id"))
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonDelete error: %v", err)
		return internalError("PersonDelete", err)
	}
	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}
