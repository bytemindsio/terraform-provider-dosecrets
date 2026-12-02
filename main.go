// Command terraform-provider-dosecrets serves the dosecrets Terraform provider.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/bytemindsio/terraform-provider-dosecrets/internal/provider"
)

// version is set at build time by the release process.
var version = "dev"

// address is used by Terraform only when the provider runs in debug mode.
const address = "registry.terraform.io/bytemindsio/dosecrets"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: address,
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
