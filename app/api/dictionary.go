package api

import (
	"errors"
	"strconv"

	"github.com/SideCloudGroup/NLang/app/common"
	"github.com/SideCloudGroup/NLang/app/service"
	"github.com/gin-gonic/gin"
)

type DictionaryHandler struct{ svc *service.DictionaryService }

func NewDictionaryHandler(svc *service.DictionaryService) *DictionaryHandler {
	return &DictionaryHandler{svc: svc}
}

func respond(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		common.OK(c, data)
	case errors.Is(err, service.ErrInvalid):
		common.Fail(c, 400, 12001, err.Error())
	case errors.Is(err, service.ErrNotFound):
		common.Fail(c, 404, 12002, err.Error())
	case errors.Is(err, service.ErrConflict):
		common.Fail(c, 409, 12003, err.Error())
	default:
		common.InternalError(c, err)
	}
}

func pagination(c *gin.Context) (limit, offset int, ok bool) {
	limit, err1 := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, err2 := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err1 != nil || err2 != nil {
		common.Fail(c, 400, 12001, "分页参数应为整数")
		return 0, 0, false
	}
	return limit, offset, true
}

func (h *DictionaryHandler) Lookup(c *gin.Context) {
	limit, offset, ok := pagination(c)
	if !ok {
		return
	}
	entries, err := h.svc.Lookup(c.Request.Context(), c.Query("abbr"), limit, offset)
	respond(c, entries, err)
}

func (h *DictionaryHandler) Segment(c *gin.Context) {
	var input struct {
		Text string `json:"text"`
	}
	if !common.BindJSON(c, &input) {
		return
	}
	result, err := h.svc.Segment(c.Request.Context(), input.Text)
	respond(c, result, err)
}

func (h *DictionaryHandler) List(c *gin.Context) {
	limit, offset, ok := pagination(c)
	if !ok {
		return
	}
	page, err := h.svc.List(c.Request.Context(), c.Query("q"), limit, offset)
	respond(c, page, err)
}

type entryInput struct {
	ID    int64  `json:"id"`
	Abbr  string `json:"abbr"`
	Value string `json:"value"`
}

func (h *DictionaryHandler) Create(c *gin.Context) {
	var input entryInput
	if !common.BindJSON(c, &input) {
		return
	}
	entry, err := h.svc.CreateWithCandidates(c.Request.Context(), input.Abbr, input.Value)
	if err != nil {
		respond(c, nil, err)
		return
	}
	common.Created(c, entry)
}

func (h *DictionaryHandler) Update(c *gin.Context) {
	var input entryInput
	if !common.BindJSON(c, &input) {
		return
	}
	entry, err := h.svc.Update(c.Request.Context(), input.ID, input.Abbr, input.Value)
	respond(c, entry, err)
}

func (h *DictionaryHandler) Delete(c *gin.Context) {
	var input struct {
		ID int64 `json:"id"`
	}
	if !common.BindJSON(c, &input) {
		return
	}
	respond(c, gin.H{}, h.svc.Delete(c.Request.Context(), input.ID))
}
