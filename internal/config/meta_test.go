package config_test

import (
	"strings"
	"testing"

	"github.com/drldavis/mithril/internal/config"
)

func TestMetaConfigurationThroughLoadServe(t *testing.T) {
	for _, test := range []struct {
		name, env, redirect string
		invalid             bool
	}{
		{"https", "production", "https://mithril.test/oauth/meta/callback", false},
		{"local", "development", "http://localhost:8080/oauth/meta/callback", false},
		{"ipv6", "development", "http://[::1]:8080/oauth/meta/callback", false},
		{"production http", "production", "http://localhost/oauth/meta/callback", true},
		{"remote http", "development", "http://mithril.test/oauth/meta/callback", true},
		{"query", "production", "https://mithril.test/oauth/meta/callback?secret=x", true},
		{"fragment", "production", "https://mithril.test/oauth/meta/callback#x", true},
		{"userinfo", "production", "https://user:secret@mithril.test/oauth/meta/callback", true},
		{"wrong path", "production", "https://mithril.test/callback", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := validServeEnvironment()
			values["APP_ENV"] = test.env
			values["META_APP_ID"] = "1234"
			values["META_APP_SECRET"] = "synthetic-meta-secret"
			values["META_LOGIN_CONFIG_ID"] = "5678"
			values["META_PARTNER_BUSINESS_ID"] = "9876"
			values["META_PARTNER_SYSTEM_USER_TOKEN"] = "synthetic-partner-token"
			values["META_REDIRECT_URI"] = test.redirect
			got, err := config.LoadServe(environment(values))
			if (err != nil) != test.invalid {
				t.Fatalf("LoadServe error = %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "synthetic-meta-secret") {
				t.Fatal("secret leaked")
			}
			if err == nil && !got.Meta.Configured() {
				t.Fatal("valid configuration disabled")
			}
		})
	}
	keys := []string{"META_APP_ID", "META_APP_SECRET", "META_LOGIN_CONFIG_ID", "META_PARTNER_BUSINESS_ID", "META_PARTNER_SYSTEM_USER_TOKEN", "META_REDIRECT_URI"}
	for _, missing := range keys {
		values := validServeEnvironment()
		values["META_APP_ID"] = "1234"
		values["META_APP_SECRET"] = "synthetic-meta-secret"
		values["META_LOGIN_CONFIG_ID"] = "5678"
		values["META_PARTNER_BUSINESS_ID"] = "9876"
		values["META_PARTNER_SYSTEM_USER_TOKEN"] = "synthetic-partner-token"
		values["META_REDIRECT_URI"] = "https://mithril.test/oauth/meta/callback"
		delete(values, missing)
		if _, err := config.LoadServe(environment(values)); err == nil {
			t.Fatalf("accepted missing %s", missing)
		}
	}
	values := validServeEnvironment()
	values["META_APP_ID"] = "not-an-id"
	if _, err := config.LoadServe(environment(values)); err == nil {
		t.Fatal("accepted invalid app ID")
	}
	got, err := config.LoadServe(environment(validServeEnvironment()))
	if err != nil || got.Meta.Configured() {
		t.Fatalf("unconfigured startup: %v", err)
	}
}
