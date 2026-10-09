package config_test

import (
	"github.com/drldavis/mithril/internal/config"
	"testing"
)

func TestReportingTestModeConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, flag, app, square string
		wantEnabled, wantError  bool
	}{
		{"default", "", "development", "sandbox", false, false},
		{"enabled", "true", "development", "sandbox", true, false},
		{"disabled", "false", "production", "production", false, false},
		{"invalid", "sometimes", "development", "sandbox", false, true},
		{"production app", "true", "production", "sandbox", false, true},
		{"production Square", "true", "development", "production", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := validServeEnvironment()
			for k, v := range map[string]string{
				"REPORTING_TEST_MODE": tc.flag, "APP_ENV": tc.app, "SQUARE_ENVIRONMENT": tc.square,
				"SQUARE_APPLICATION_ID": "test-id", "SQUARE_APPLICATION_SECRET": "test-secret", "SQUARE_REDIRECT_URI": "https://app.test/oauth/square/callback",
				"META_APP_ID": "123", "META_APP_SECRET": "test-secret", "META_LOGIN_CONFIG_ID": "456", "META_PARTNER_BUSINESS_ID": "789", "META_PARTNER_SYSTEM_USER_TOKEN": "test-token", "META_REDIRECT_URI": "https://app.test/oauth/meta/callback",
			} {
				values[k] = v
			}
			got, err := config.LoadServe(environment(values))
			if (err != nil) != tc.wantError || got.ReportingTestMode != tc.wantEnabled {
				t.Fatalf("enabled=%v error=%v", got.ReportingTestMode, err)
			}
		})
	}
}
