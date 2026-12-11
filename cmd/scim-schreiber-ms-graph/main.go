package main

import (
	"log/slog"
	"os"
	"strconv"

	"github.com/elimity-com/scim"
	"github.com/josegomezr/scim-schreiber-ldap/internal/msgraph"
	"github.com/josegomezr/scim-schreiber-ldap/internal/server"
)

type Config struct {
	ClientId           string
	ClientSecret       string
	TenantId           string
	TenantDomain       string
	OnMicrosoftDomain  string
	ReturnGroupMembers bool
}

func main() {
	slog.SetDefault(server.GetLogger())

	returnGroupMembers := false
	if val, ok := os.LookupEnv("SCIM_SCHREIBER_RETURN_GROUP_MEMBERS"); ok {
		b, err := strconv.ParseBool(val)
		if err == nil {
			returnGroupMembers = b
		}
	}

	cfg := Config{
		ClientId:           os.Getenv("AZURE_CLIENT_ID"),
		ClientSecret:       os.Getenv("AZURE_CLIENT_SECRET"),
		TenantId:           os.Getenv("AZURE_TENANT_ID"),
		TenantDomain:       os.Getenv("AZURE_TENANT_DOMAIN"),
		OnMicrosoftDomain:  os.Getenv("AZURE_ONMICROSOFT_DOMAIN"),
		ReturnGroupMembers: returnGroupMembers,
	}

	msgraphClient, err := createMsGraphClientDefault(&cfg)

	if err != nil {
		slog.Error("Failed to create client", "err", err)
		return
	}

	scimServer, err := createSCIMServer(cfg, msgraphClient)

	if err != nil {
		slog.Error("Failed to create server", "err", err)
		return
	}

	server.StartHttpServer(scimServer, server.ResponseHeaderMiddleware)
}

func createMsGraphClientDefault(cfg *Config) (*msgraph.Client, error) {
	msgraphClient, err := createMsGraphClient(func(mscfg *msgraph.Config) {
		mscfg.ClientId = cfg.ClientId
		mscfg.ClientSecret = cfg.ClientSecret
		mscfg.TenantId = cfg.TenantId
		mscfg.TenantDomain = cfg.TenantDomain
		mscfg.OnMicrosoftDomain = cfg.OnMicrosoftDomain
		mscfg.ReturnGroupMembers = cfg.ReturnGroupMembers
	})

	if err != nil {
		return nil, err
	}

	// Fail early if the credentials don't work
	if err := msgraphClient.NegotiateAccessToken(); err != nil {
		return nil, err
	}

	return msgraphClient, nil
}

func createMsGraphClient(opts ...msgraph.ConfiguratorFn) (*msgraph.Client, error) {
	return msgraph.NewClient(opts...)
}

func createSCIMServer(cfg Config, msgraphClient *msgraph.Client) (scim.Server, error) {
	// PATCH is only implemented for group memberships, so it is not advertised:
	// otherwise authentik would send attribute updates (e.g. displayName) via
	// PATCH instead of PUT.
	config := server.NewSCIMConfig()

	return server.NewSCIMServer(
		UserHandler{
			cfg:    &cfg,
			client: msgraphClient,
		},
		GroupHandler{
			cfg:    &cfg,
			client: msgraphClient,
		},
		config,
		nil,
		nil,
	)
}
