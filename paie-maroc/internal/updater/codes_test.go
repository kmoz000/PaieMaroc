package updater

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
)

func TestErrorCodesAreStable(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w (code %d)", ErrBlocked, 403), telemetry.CodeUpdateBlocked},
		{fmt.Errorf("x: %w", ErrSignature), telemetry.CodeUpdateSignature},
		{timeoutError("le manifeste", 0), telemetry.CodeUpdateUnreachable},
		{errPermanent{errors.New("mise à jour préparée altérée")}, telemetry.CodeUpdatePackage},
		{errPermanent{telemetry.WithCode(telemetry.CodeUpdateSignature, errors.New("signature"))}, telemetry.CodeUpdateSignature},
		{context.DeadlineExceeded, telemetry.CodeUpdateUnreachable},
		{errors.New("karim.benali"), telemetry.CodeUpdateFailed},
	}
	for _, c := range cases {
		if got := ErrorCode(c.err); got != c.want {
			t.Errorf("ErrorCode(%v) = %s, want %s", c.err, got, c.want)
		}
	}
	if got := applyErrorCode(errors.New("fichier verrouillé")); got != telemetry.CodeUpdateApplyFailed {
		t.Errorf("applyErrorCode = %s", got)
	}
	if rollbackCode(Applied{LastReason: "x"}) != telemetry.CodeRollbackStartFailed ||
		rollbackCode(Applied{}) != telemetry.CodeRollbackNoDatabase ||
		rollbackCode(Applied{LastReason: "x", Inconclusive: MaxInconclusiveStarts}) != telemetry.CodeRollbackInconclusive {
		t.Error("rollbackCode")
	}
}
