package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWithTraceInjectsChainHeaders(t *testing.T) {
	var requestID, gtabTraceID, gtabToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID = r.Header.Get(RequestIDHeader)
		gtabTraceID = r.Header.Get(GTabTraceIDHeader)
		gtabToken = r.Header.Get("X-gtab-token")
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"portals":[]}}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/whotoken"}
	ctx := WithTrace(context.Background(), "req-12345678", "gtab-abcdef0123456789")
	if _, err := c.ListPortals(ctx); err != nil {
		t.Fatalf("ListPortals 失败: %v", err)
	}
	if requestID != "req-12345678" || gtabTraceID != "gtab-abcdef0123456789" {
		t.Fatalf("B→C 请求头不符: request=%q gtab=%q", requestID, gtabTraceID)
	}
	if gtabToken != "" {
		t.Fatalf("会话凭据不应出现在 B→C 请求里: %q", gtabToken)
	}
}

func TestWithTraceDropsInvalidIDs(t *testing.T) {
	var requestID, gtabTraceID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID = r.Header.Get(RequestIDHeader)
		gtabTraceID = r.Header.Get(GTabTraceIDHeader)
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"portals":[]}}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/whotoken"}
	ctx := WithTrace(context.Background(), "bad", "bad id")
	if _, err := c.ListPortals(ctx); err != nil {
		t.Fatalf("ListPortals 失败: %v", err)
	}
	if requestID != "" || gtabTraceID != "" {
		t.Fatalf("非法链路 ID 不应注入: request=%q gtab=%q", requestID, gtabTraceID)
	}
	if _, err := c.ListPortals(context.Background()); err != nil {
		t.Fatalf("无链路上下文时 ListPortals 仍应可用: %v", err)
	}
}
