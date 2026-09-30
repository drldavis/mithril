package app

import (
	"strings"
	"time"

	"github.com/drldavis/mithril/internal/config"
	"github.com/drldavis/mithril/internal/handler"
	"github.com/drldavis/mithril/internal/httpapi"
	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func addMetaRoutes(routes *httpapi.ProtectedRoutes, settings config.Meta, pool *pgxpool.Pool, credentials *service.ProviderCredentialService) {
	var client *meta.Client
	if settings.Configured() {
		client = meta.NewClient(meta.Config{AppID: settings.AppID, AppSecret: settings.AppSecret,
			LoginConfigID:     settings.LoginConfigID,
			PartnerBusinessID: settings.PartnerBusinessID, PartnerSystemUserToken: settings.PartnerSystemUserToken,
			RedirectURI: settings.RedirectURI})
	}
	connections := store.NewMetaConnectionStore(pool)
	routes.Connections = handler.NewConnections(service.NewConnectionService(connections, time.Now))
	routes.Meta = handler.NewMetaConnection(service.NewMetaConnectionService(connections, credentials, client, time.Now),
		strings.HasPrefix(settings.RedirectURI, "https://"))
}
