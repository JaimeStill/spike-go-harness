//go:build integration

package integration_test

import (
	"testing"

	"github.com/JaimeStill/spike-go-harness/lab/integration"
)

func TestMain(m *testing.M) { integration.Main(m) }
