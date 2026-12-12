package store_test

import (
	"os"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// TestMain runs the package against a throwaway PostgreSQL cluster; every
// test gets its own database through pgtest.DSN.
func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }
