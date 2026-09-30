package config

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

type Meta struct {
	AppID                  string
	AppSecret              string
	LoginConfigID          string
	PartnerBusinessID      string
	PartnerSystemUserToken string
	RedirectURI            string
}

func (m Meta) Configured() bool { return m.AppID != "" }

func loadMeta(getenv Getenv, environment string) (Meta, error) {
	result := Meta{AppID: strings.TrimSpace(getenv("META_APP_ID")), AppSecret: strings.TrimSpace(getenv("META_APP_SECRET")),
		LoginConfigID:          strings.TrimSpace(getenv("META_LOGIN_CONFIG_ID")),
		PartnerBusinessID:      strings.TrimSpace(getenv("META_PARTNER_BUSINESS_ID")),
		PartnerSystemUserToken: strings.TrimSpace(getenv("META_PARTNER_SYSTEM_USER_TOKEN")),
		RedirectURI:            strings.TrimSpace(getenv("META_REDIRECT_URI"))}
	if result == (Meta{}) {
		return result, nil
	}
	numeric := regexp.MustCompile(`^[0-9]+$`)
	invalid := errors.New("Meta requires valid META_APP_ID, META_APP_SECRET, META_LOGIN_CONFIG_ID, META_PARTNER_BUSINESS_ID, META_PARTNER_SYSTEM_USER_TOKEN and META_REDIRECT_URI together")
	if !numeric.MatchString(result.AppID) || !numeric.MatchString(result.LoginConfigID) ||
		result.AppSecret == "" || !numeric.MatchString(result.PartnerBusinessID) ||
		result.PartnerSystemUserToken == "" {
		return Meta{}, invalid
	}
	redirect, err := url.Parse(result.RedirectURI)
	if err != nil || redirect.Hostname() == "" || redirect.User != nil || redirect.RawQuery != "" ||
		redirect.ForceQuery || redirect.Fragment != "" || redirect.Path != "/oauth/meta/callback" || redirect.RawPath != "" {
		return Meta{}, invalid
	}
	loopback := redirect.Hostname() == "localhost" || redirect.Hostname() == "127.0.0.1" || redirect.Hostname() == "::1"
	if redirect.Scheme != "https" && !(environment == "development" && redirect.Scheme == "http" && loopback) {
		return Meta{}, invalid
	}
	return result, nil
}
