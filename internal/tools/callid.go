package tools

import "context"

type callIDKey struct{}

// WithCallID gives a tool call's id to the tool that runs it, through ctx.
func WithCallID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, callIDKey{}, id)
}

// CallID is the id of the tool call ctx runs ("" when none is known): an
// MCP server gets it in the call's _meta, as "kyro/call_id".
func CallID(ctx context.Context) string {
	id, _ := ctx.Value(callIDKey{}).(string)
	return id
}
