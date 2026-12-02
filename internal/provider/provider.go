// Package provider implements the dosecrets Terraform provider for
// DigitalOcean Secrets Manager.
package provider

import (
	"context"
	"fmt"
	"net/url"
	"os"

	"github.com/digitalocean/godo"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"golang.org/x/oauth2"
)

const (
	// Environment variables read by the provider. They are the same as
	// the ones the official DigitalOcean provider reads.
	envToken       = "DIGITALOCEAN_TOKEN"
	envAccessToken = "DIGITALOCEAN_ACCESS_TOKEN"
	envAPIURL      = "DIGITALOCEAN_API_URL"

	defaultAPIEndpoint = "https://api.digitalocean.com"
)

var (
	_ provider.Provider                       = (*dosecretsProvider)(nil)
	_ provider.ProviderWithEphemeralResources = (*dosecretsProvider)(nil)
)

// Client is the configured API client passed to resources, ephemeral
// resources and data sources.
type Client struct {
	Godo *godo.Client
}

type dosecretsProvider struct {
	version string
}

type providerModel struct {
	Token       types.String `tfsdk:"token"`
	APIEndpoint types.String `tfsdk:"api_endpoint"`
}

// New returns a constructor for the provider with the given version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &dosecretsProvider{version: version}
	}
}

func (p *dosecretsProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "dosecrets"
	resp.Version = p.version
}

func (p *dosecretsProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages secrets in DigitalOcean Secrets Manager.",
		Attributes: map[string]schema.Attribute{
			"token": schema.StringAttribute{
				Description: "DigitalOcean API token. Can also be set with the " + envToken +
					" or " + envAccessToken + " environment variable.",
				Optional:  true,
				Sensitive: true,
			},
			"api_endpoint": schema.StringAttribute{
				Description: "Base URL of the DigitalOcean API. Can also be set with the " + envAPIURL +
					" environment variable. Defaults to " + defaultAPIEndpoint + ".",
				Optional: true,
			},
		},
	}
}

func (p *dosecretsProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Values that are not known yet (e.g. taken from another resource)
	// are resolved in a later run; build no client until then.
	if cfg.Token.IsUnknown() || cfg.APIEndpoint.IsUnknown() {
		return
	}

	token := firstNonEmpty(cfg.Token.ValueString(), os.Getenv(envToken), os.Getenv(envAccessToken))
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"),
			"Missing DigitalOcean API token",
			fmt.Sprintf("Set the provider argument token or the environment variable %s or %s.",
				envToken, envAccessToken))
		return
	}

	endpoint := firstNonEmpty(cfg.APIEndpoint.ValueString(), os.Getenv(envAPIURL), defaultAPIEndpoint)
	if err := validateEndpoint(endpoint); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("api_endpoint"),
			"Invalid DigitalOcean API endpoint", err.Error())
		return
	}

	// The HTTP client outlives this request, so it must not use its context.
	httpClient := oauth2.NewClient(context.Background(), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token}))
	godoClient, err := godo.New(httpClient,
		godo.SetBaseURL(endpoint),
		godo.SetUserAgent("terraform-provider-dosecrets/"+p.version),
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create DigitalOcean API client", err.Error())
		return
	}

	client := &Client{Godo: godoClient}
	resp.ResourceData = client
	resp.DataSourceData = client
	resp.EphemeralResourceData = client
}

func (p *dosecretsProvider) Resources(context.Context) []func() resource.Resource {
	return nil
}

func (p *dosecretsProvider) EphemeralResources(context.Context) []func() ephemeral.EphemeralResource {
	return nil
}

func (p *dosecretsProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func validateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("%q is not a valid URL: %w", endpoint, err)
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("%q must be an absolute http or https URL, for example %s", endpoint, defaultAPIEndpoint)
	}
	return nil
}
