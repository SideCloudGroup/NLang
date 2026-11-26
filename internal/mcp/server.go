package mcp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/SideCloudGroup/NLang/app/model"
	"github.com/SideCloudGroup/NLang/app/service"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type dictionary interface {
	Lookup(context.Context, string, int, int) ([]model.Entry, error)
	Segment(context.Context, string) (model.SegmentResult, error)
	CreateWithCandidates(context.Context, string, string) (model.CreateResult, error)
	Update(context.Context, int64, string, string) (model.Entry, error)
	Delete(context.Context, int64) error
}

// NewHandler serves Streamable HTTP. A stateless transport checks the supplied
// credential on each request, including calls made after the client logged out.
func NewHandler(svc dictionary, authorized func(*http.Request) bool) http.Handler {
	public := newServer(svc, false)
	admin := newServer(svc, true)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			public.ServeHTTP(w, r)
			return
		}
		if !authorized(r) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="NLang"`)
			http.Error(w, "Invalid or expired token", http.StatusUnauthorized)
			return
		}
		admin.ServeHTTP(w, r)
	})
	return http.NewCrossOriginProtection().Handler(handler)
}

type lookupInput struct {
	Abbr   string `json:"abbr" jsonschema:"要精确查询的缩写"`
	Limit  *int   `json:"limit,omitempty" jsonschema:"每页 1 至 100 条，默认 50 条"`
	Offset int    `json:"offset,omitempty" jsonschema:"跳过的记录数，默认 0"`
}

type lookupResult struct {
	Entries []model.Entry `json:"entries"`
}

type segmentInput struct {
	Text string `json:"text" jsonschema:"连续缩写，例如 nsbsnlk"`
}

type entryInput struct {
	Abbr  string `json:"abbr" jsonschema:"词条缩写"`
	Value string `json:"value" jsonschema:"该缩写对应的一条释义"`
}

type updateInput struct {
	ID    int64  `json:"id" jsonschema:"要更新的词条 ID"`
	Abbr  string `json:"abbr" jsonschema:"更新后的缩写"`
	Value string `json:"value" jsonschema:"更新后的释义"`
}

type entryID struct {
	ID int64 `json:"id" jsonschema:"词条 ID"`
}

func newServer(svc dictionary, writable bool) http.Handler {
	server := sdk.NewServer(&sdk.Implementation{Name: "NLang", Version: "1.0.0"}, nil)
	readOnly := &sdk.ToolAnnotations{ReadOnlyHint: true}
	addTool(server, &sdk.Tool{Name: "lookup", Description: "精确查询缩写的释义，可分页。", Annotations: readOnly}, func(ctx context.Context, in lookupInput) (lookupResult, error) {
		limit := 50
		if in.Limit != nil {
			limit = *in.Limit
		}
		entries, err := svc.Lookup(ctx, in.Abbr, limit, in.Offset)
		return lookupResult{Entries: entries}, err
	})
	addTool(server, &sdk.Tool{Name: "segment", Description: "将连续缩写切分为完整的词条组合，返回每段的释义。", Annotations: readOnly}, func(ctx context.Context, in segmentInput) (model.SegmentResult, error) {
		return svc.Segment(ctx, in.Text)
	})
	if writable {
		addTool(server, &sdk.Tool{Name: "create_entry", Description: "新增词条，自动收录有其他词条佐证的短词，并返回本次新增的短词和来源。"}, func(ctx context.Context, in entryInput) (model.CreateResult, error) {
			return svc.CreateWithCandidates(ctx, in.Abbr, in.Value)
		})
		addTool(server, &sdk.Tool{Name: "update_entry", Description: "按 ID 更新词条的缩写和释义，需提供两个字段。"}, func(ctx context.Context, in updateInput) (model.Entry, error) {
			return svc.Update(ctx, in.ID, in.Abbr, in.Value)
		})
		addTool(server, &sdk.Tool{Name: "delete_entry", Description: "按 ID 删除一条词条。"}, func(ctx context.Context, in entryID) (entryID, error) {
			return in, svc.Delete(ctx, in.ID)
		})
	}
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		MaxRequestBodyBytes:          64 << 10,
		PropagateRequestCancellation: true,
	})
}

func addTool[In, Out any](server *sdk.Server, tool *sdk.Tool, run func(context.Context, In) (Out, error)) {
	sdk.AddTool(server, tool, func(ctx context.Context, _ *sdk.CallToolRequest, input In) (*sdk.CallToolResult, Out, error) {
		out, err := run(ctx, input)
		if err != nil && !errors.Is(err, service.ErrInvalid) && !errors.Is(err, service.ErrConflict) && !errors.Is(err, service.ErrNotFound) {
			slog.ErrorContext(ctx, "MCP tool failed", "tool", tool.Name, "error", err)
			err = errors.New("词库暂时无法访问")
		}
		return nil, out, err
	})
}
