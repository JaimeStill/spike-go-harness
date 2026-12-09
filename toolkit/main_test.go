package toolkit_test

import (
	"testing"

	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
)

var children = map[string]jsonltest.Child{}

func TestMain(m *testing.M) { jsonltest.Main(children, m.Run) }
