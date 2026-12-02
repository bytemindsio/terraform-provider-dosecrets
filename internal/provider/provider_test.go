package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalocean/godo"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// clearEnv unsets every environment variable the provider reads, so the
// developer's or the CI runner's environment cannot influence a test.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{envToken, envAccessToken, envAPIURL} {
		t.Setenv(name, "")
	}
}

// providerConfig builds a provider configuration. A nil pointer means the
// attribute is not set; unknown marks the attribute as not yet known.
type providerConfig struct {
	token       *string
	apiEndpoint *string
	unknown     string
}

func (c providerConfig) value(t *testing.T, s tftypes.Type) tftypes.Value {
	t.Helper()
	attr := func(name string, v *string) tftypes.Value {
		if c.unknown == name {
			return tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		}
		if v == nil {
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, *v)
	}
	return tftypes.NewValue(s, map[string]tftypes.Value{
		"token":        attr("token", c.token),
		"api_endpoint": attr("api_endpoint", c.apiEndpoint),
	})
}

func ptr(s string) *string { return &s }

func configure(t *testing.T, cfg providerConfig) provider.ConfigureResponse {
	t.Helper()
	ctx := context.Background()
	p := New("test")()

	var schemaResp provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("schema: %v", schemaResp.Diagnostics)
	}

	req := provider.ConfigureRequest{
		Config: tfsdk.Config{
			Schema: schemaResp.Schema,
			Raw:    cfg.value(t, schemaResp.Schema.Type().TerraformType(ctx)),
		},
	}
	var resp provider.ConfigureResponse
	p.Configure(ctx, req, &resp)
	return resp
}

func configuredClient(t *testing.T, resp provider.ConfigureResponse) *Client {
	t.Helper()
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	c, ok := resp.ResourceData.(*Client)
	if !ok || c == nil {
		t.Fatalf("ResourceData is %T, want *Client", resp.ResourceData)
	}
	for name, data := range map[string]any{
		"DataSourceData":        resp.DataSourceData,
		"EphemeralResourceData": resp.EphemeralResourceData,
	} {
		if data != c {
			t.Errorf("%s is not the same client as ResourceData", name)
		}
	}
	return c
}

// authHeader sends one request through the configured client to a test
// server and returns the Authorization header the server received.
func authHeader(t *testing.T, endpointFor func(serverURL string) providerConfig) string {
	t.Helper()
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"account":{}}`))
	}))
	defer srv.Close()

	c := configuredClient(t, configure(t, endpointFor(srv.URL)))
	if _, _, err := c.Godo.Account.Get(context.Background()); err != nil {
		t.Fatalf("request through configured client: %v", err)
	}
	return got
}

func TestProviderSchemaIsValid(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("schema diagnostic: %s: %s", d.Summary, d.Detail)
		}
	}

	attrs := map[string]*tfprotov6.SchemaAttribute{}
	for _, a := range resp.Provider.Block.Attributes {
		attrs[a.Name] = a
	}
	token, ok := attrs["token"]
	if !ok || !token.Optional || !token.Sensitive {
		t.Errorf("token must be an optional, sensitive attribute, got %+v", token)
	}
	endpoint, ok := attrs["api_endpoint"]
	if !ok || !endpoint.Optional || endpoint.Sensitive {
		t.Errorf("api_endpoint must be an optional, non-sensitive attribute, got %+v", endpoint)
	}
}

func TestProviderMetadataTypeName(t *testing.T) {
	var resp provider.MetadataResponse
	New("1.2.3")().Metadata(context.Background(), provider.MetadataRequest{}, &resp)
	if resp.TypeName != "dosecrets" {
		t.Errorf("TypeName = %q, want %q", resp.TypeName, "dosecrets")
	}
	if resp.Version != "1.2.3" {
		t.Errorf("Version = %q, want %q", resp.Version, "1.2.3")
	}
}

func TestConfigureTokenSources(t *testing.T) {
	tests := []struct {
		name       string
		token      *string
		envToken   string
		envAccess  string
		wantBearer string
	}{
		{name: "token argument", token: ptr("from-config"), wantBearer: "from-config"},
		{name: "token argument wins over environment", token: ptr("from-config"), envToken: "from-env", envAccess: "from-access-env", wantBearer: "from-config"},
		{name: "DIGITALOCEAN_TOKEN", envToken: "from-env", wantBearer: "from-env"},
		{name: "DIGITALOCEAN_TOKEN wins over DIGITALOCEAN_ACCESS_TOKEN", envToken: "from-env", envAccess: "from-access-env", wantBearer: "from-env"},
		{name: "DIGITALOCEAN_ACCESS_TOKEN", envAccess: "from-access-env", wantBearer: "from-access-env"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(envToken, tt.envToken)
			t.Setenv(envAccessToken, tt.envAccess)

			got := authHeader(t, func(url string) providerConfig {
				return providerConfig{token: tt.token, apiEndpoint: ptr(url)}
			})
			if want := "Bearer " + tt.wantBearer; got != want {
				t.Errorf("Authorization = %q, want %q", got, want)
			}
		})
	}
}

func TestConfigureMissingToken(t *testing.T) {
	clearEnv(t)
	for name, token := range map[string]*string{"unset": nil, "empty": ptr("")} {
		t.Run(name, func(t *testing.T) {
			resp := configure(t, providerConfig{token: token})
			if !resp.Diagnostics.HasError() {
				t.Fatal("expected an error when no token is configured")
			}
			detail := resp.Diagnostics.Errors()[0].Detail()
			for _, want := range []string{"token", envToken, envAccessToken} {
				if !strings.Contains(detail, want) {
					t.Errorf("error detail %q does not mention %q", detail, want)
				}
			}
			if resp.ResourceData != nil {
				t.Error("ResourceData must stay nil on error")
			}
		})
	}
}

func TestConfigureAPIEndpoint(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		clearEnv(t)
		c := configuredClient(t, configure(t, providerConfig{token: ptr("t")}))
		if got := c.Godo.BaseURL.String(); got != defaultAPIEndpoint {
			t.Errorf("BaseURL = %q, want %q", got, defaultAPIEndpoint)
		}
	})

	t.Run("argument", func(t *testing.T) {
		clearEnv(t)
		t.Setenv(envAPIURL, "https://env.example.test")
		c := configuredClient(t, configure(t, providerConfig{token: ptr("t"), apiEndpoint: ptr("https://config.example.test")}))
		if got := c.Godo.BaseURL.String(); got != "https://config.example.test" {
			t.Errorf("BaseURL = %q, want the api_endpoint argument", got)
		}
	})

	t.Run("DIGITALOCEAN_API_URL", func(t *testing.T) {
		clearEnv(t)
		t.Setenv(envAPIURL, "https://env.example.test")
		c := configuredClient(t, configure(t, providerConfig{token: ptr("t")}))
		if got := c.Godo.BaseURL.String(); got != "https://env.example.test" {
			t.Errorf("BaseURL = %q, want DIGITALOCEAN_API_URL", got)
		}
	})

	t.Run("requests go to the endpoint", func(t *testing.T) {
		clearEnv(t)
		got := authHeader(t, func(url string) providerConfig {
			return providerConfig{token: ptr("t"), apiEndpoint: ptr(url)}
		})
		if got != "Bearer t" {
			t.Errorf("test server got Authorization %q, want %q", got, "Bearer t")
		}
	})

	for _, invalid := range []string{"not a url", "api.digitalocean.com", "ftp://api.digitalocean.com", "https://"} {
		t.Run("invalid "+invalid, func(t *testing.T) {
			clearEnv(t)
			resp := configure(t, providerConfig{token: ptr("t"), apiEndpoint: ptr(invalid)})
			if !resp.Diagnostics.HasError() {
				t.Fatalf("expected an error for api_endpoint %q", invalid)
			}
		})
	}
}

func TestConfigureUserAgent(t *testing.T) {
	clearEnv(t)
	c := configuredClient(t, configure(t, providerConfig{token: ptr("t")}))
	if !strings.Contains(c.Godo.UserAgent, "terraform-provider-dosecrets/test") {
		t.Errorf("UserAgent = %q, want it to contain terraform-provider-dosecrets/test", c.Godo.UserAgent)
	}
}

func TestConfigureUnknownValuesDeferClient(t *testing.T) {
	for _, attr := range []string{"token", "api_endpoint"} {
		t.Run(attr, func(t *testing.T) {
			clearEnv(t)
			resp := configure(t, providerConfig{token: ptr("t"), unknown: attr})
			if resp.Diagnostics.HasError() {
				t.Fatalf("unknown %s must not be an error: %v", attr, resp.Diagnostics)
			}
			if resp.ResourceData != nil {
				t.Errorf("no client may be built while %s is unknown", attr)
			}
		})
	}
}

// Compile-time check that the configured client exposes godo.
var _ *godo.Client = (&Client{}).Godo
