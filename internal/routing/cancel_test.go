package routing

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRouteContextCancelsScoringWithoutSwitch(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		close(started)
		select {
		case <-req.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	provider, err := NewRoutedProviderFromList([]providerCfg{
		{Tier: "low", Model: "lo", URL: server.URL, APIKey: "test"},
		{Tier: "high", Model: "hi", URL: server.URL, APIKey: "test"},
	}, "low", map[string]int{"medium_max": 4})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- provider.RouteContext(ctx, "随便说点什么", "[]") }()
	select {
	case <-started:
		cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("no request")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || provider.Model() != "lo" {
			t.Fatalf("model=%s err=%v", provider.Model(), err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scoring did not cancel")
	}
}
