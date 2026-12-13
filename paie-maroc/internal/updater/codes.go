package updater

import (
	"context"
	"errors"
	"net"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
)

// ErrorCode is the stable code of an updater error: crash reports send it
// instead of the error text.
func ErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrBlocked):
		return telemetry.CodeUpdateBlocked
	case errors.Is(err, ErrHTMLPage):
		return telemetry.CodeUpdateHTMLPage
	case errors.Is(err, ErrSignature):
		return telemetry.CodeUpdateSignature
	case errors.Is(err, ErrExpired):
		return telemetry.CodeUpdateManifest
	}
	if code := telemetry.CodeOf(err); code != "" {
		return code
	}
	var permanent errPermanent
	if errors.As(err, &permanent) {
		return telemetry.CodeUpdatePackage
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded) {
		return telemetry.CodeUpdateUnreachable
	}
	return telemetry.CodeUpdateFailed
}

// applyErrorCode is ErrorCode for a failed installation of a ready update.
func applyErrorCode(err error) string {
	if code := ErrorCode(err); code != telemetry.CodeUpdateFailed {
		return code
	}
	return telemetry.CodeUpdateApplyFailed
}

// rollbackCode classifies why an update was rolled back.
func rollbackCode(applied Applied) string {
	switch {
	case applied.Inconclusive >= MaxInconclusiveStarts:
		return telemetry.CodeRollbackInconclusive
	case applied.LastReason == "":
		return telemetry.CodeRollbackNoDatabase
	}
	return telemetry.CodeRollbackStartFailed
}
