package routing

import "testing"

func TestKeywordScore(t *testing.T) {
	if s := keywordScore("设计一个分布式系统"); s != 9 {
		t.Errorf("design should score 9, got %d", s)
	}
	if s := keywordScore("卧槽这什么玩意"); s != 10 {
		t.Errorf("anger should score 10, got %d", s)
	}
	if s := keywordScore("随便说点什么"); s != 4 {
		t.Errorf("neutral should score 4, got %d", s)
	}
	if s := keywordScore("implement a new feature"); s != 5 {
		t.Errorf("implement should score 5, got %d", s)
	}
	if s := keywordScore("fix the login bug"); s != 3 {
		t.Errorf("debug should score 3, got %d", s)
	}
}

func TestRoutedProviderInit(t *testing.T) {
	rp, err := NewRoutedProviderFromList([]providerCfg{
		{Name: "lo", URL: "https://lo.com", Model: "lo", Tier: "low", APIKey: "k-lo"},
		{Name: "md", URL: "https://md.com", Model: "md", Tier: "medium", APIKey: "k-md"},
		{Name: "hi", URL: "https://hi.com", Model: "hi", Tier: "high", APIKey: "k-hi"},
	}, "medium", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rp.Model() != "md" {
		t.Errorf("default tier medium, got model %s", rp.Model())
	}
	if rp.TotalProviders() != 3 {
		t.Errorf("expected 3 providers, got %d", rp.TotalProviders())
	}
}

func TestRoutedProviderRouteKeywordLow(t *testing.T) {
	rp, err := NewRoutedProviderFromList([]providerCfg{
		{Name: "lo", URL: "https://lo.com", Model: "lo-model", Tier: "low", APIKey: "k"},
		{Name: "md", URL: "https://md.com", Model: "md-model", Tier: "medium", APIKey: "k"},
		{Name: "hi", URL: "https://hi.com", Model: "hi-model", Tier: "high", APIKey: "k"},
	}, "medium", nil)
	if err != nil {
		t.Fatal(err)
	}
	rp.Route("read the file", "[]")
	if rp.Model() != "lo-model" {
		t.Errorf("expected low tier, got %s", rp.Model())
	}
}

func TestRoutedProviderRouteKeywordHigh(t *testing.T) {
	rp, err := NewRoutedProviderFromList([]providerCfg{
		{Name: "lo", URL: "https://lo.com", Model: "lo-model", Tier: "low", APIKey: "k"},
		{Name: "md", URL: "https://md.com", Model: "md-model", Tier: "medium", APIKey: "k"},
		{Name: "hi", URL: "https://hi.com", Model: "hi-model", Tier: "high", APIKey: "k"},
	}, "medium", nil)
	if err != nil {
		t.Fatal(err)
	}
	rp.Route("design a distributed system", "[]")
	if rp.Model() != "hi-model" {
		t.Errorf("expected high tier, got %s", rp.Model())
	}
}

func TestRoutedProviderInvalidTier(t *testing.T) {
	_, err := NewRoutedProviderFromList([]providerCfg{
		{Name: "x", URL: "https://x.com", Model: "x", Tier: "super_fast", APIKey: "k"},
	}, "medium", nil)
	if err == nil {
		t.Error("expected error for invalid tier")
	}
}
