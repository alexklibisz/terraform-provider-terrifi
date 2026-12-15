package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// testAccProtoV6ProviderFactories creates a provider factory for acceptance tests.
// Every acceptance test references this to tell the test framework how to create
// our provider. It's the same provider we use in production — no mocks.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"terrifi": providerserver.NewProtocol6WithError(New()),
}

// Acceptance tests must explicitly select a target. Never default to hardware.
func TestMain(m *testing.M) {
	if os.Getenv("TF_ACC") == "" {
		os.Exit(m.Run())
	}

	switch target := os.Getenv("TERRIFI_ACC_TARGET"); target {
	case "uos":
		if os.Getenv("UNIFI_API") != "https://127.0.0.1:11443" || os.Getenv("UNIFI_API_KEY") == "" {
			fmt.Fprintln(os.Stderr, "uos requires the job-local console and a generated API key")
			os.Exit(1)
		}
		os.Exit(m.Run())
	case "hardware":
		// Hardware mode: env vars already set by direnv/.envrc.local.
		// Just run the tests directly.
		os.Exit(m.Run())
	default:
		fmt.Fprintf(os.Stderr, "unknown TERRIFI_ACC_TARGET: %s (expected 'uos' or 'hardware')\n", target)
		os.Exit(1)
	}
}

// preCheck validates that the required env vars are set before running an
// acceptance test. Called at the start of every TestAcc* function.
func preCheck(t *testing.T) {
	t.Helper()

	if os.Getenv("UNIFI_API") == "" {
		t.Fatal("UNIFI_API must be set for acceptance tests")
	}

	hasAPIKey := os.Getenv("UNIFI_API_KEY") != ""
	hasCredentials := os.Getenv("UNIFI_USERNAME") != "" && os.Getenv("UNIFI_PASSWORD") != ""
	if !hasAPIKey && !hasCredentials {
		t.Fatal("either UNIFI_API_KEY or both UNIFI_USERNAME and UNIFI_PASSWORD must be set for acceptance tests")
	}
}
