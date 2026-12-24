// Command sandboxadmin prepares the restored COPY of a real backup used by the
// Mac ↔ Windows cross-machine sync rig (e2e/cross). The backup brings its own
// user accounts, whose passwords the rig does not know, and its own local
// automation. On the copy only, it:
//
//   - adds (or resets) the admin account given by -user, with the password
//     read from $CROSS_ADMIN_PASSWORD (never on the command line);
//   - disables every time clock (pointeuse) so the copy never polls a real
//     device on the network;
//
// and prints only counts. It refuses any data dir that is not a rig sandbox
// under $TMPDIR (path containing "radex-cross"), so it can never reach the
// real data folder or its cluster.
//
//	CROSS_ADMIN_PASSWORD=… sandboxadmin -data <run>/e2e/mac/data -user cross.mac
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
)

func main() {
	dataDir := flag.String("data", "", "data dir of the rig's Mac instance (under $TMPDIR, path containing radex-cross)")
	username := flag.String("user", "cross.mac", "admin account to add or reset")
	display := flag.String("display", "Cross Mac", "display name of a new account")
	flag.Parse()
	if err := run(*dataDir, *username, *display); err != nil {
		fmt.Fprintln(os.Stderr, "sandboxadmin:", err)
		os.Exit(1)
	}
}

func run(dataDir, username, display string) error {
	dir, err := sandboxDir(dataDir)
	if err != nil {
		return err
	}
	password := os.Getenv("CROSS_ADMIN_PASSWORD")
	if err := auth.ValidatePassword(password); err != nil {
		return fmt.Errorf("CROSS_ADMIN_PASSWORD: %w", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := connect(ctx, dir)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE users SET password_hash = $1, role = 'admin', enabled = 1, updated_at = paie_now()
		WHERE lower(username) = lower($2)`, hash, username)
	if err != nil {
		return fmt.Errorf("compte: %w", err)
	}
	action := "reset"
	if tag.RowsAffected() == 0 {
		action = "added"
		if _, err := tx.Exec(ctx, `INSERT INTO users (username, display_name, role, password_hash, enabled)
			VALUES ($1, $2, 'admin', $3, 1)`, username, display, hash); err != nil {
			return fmt.Errorf("compte: %w", err)
		}
	}
	// A failed-login lock of that name would block the rig's first login.
	if _, err := tx.Exec(ctx, `DELETE FROM login_throttle WHERE key = $1`, loginUserKey(auth.NormalizeUsername(username))); err != nil {
		return fmt.Errorf("verrou de connexion: %w", err)
	}
	devices, err := tx.Exec(ctx, `UPDATE attendance_devices SET enabled = 0 WHERE enabled = 1`)
	if err != nil {
		return fmt.Errorf("pointeuses: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Printf("sandboxadmin: account %s, %d time clock(s) disabled on the copy\n", action, devices.RowsAffected())
	return nil
}

// loginUserKey mirrors internal/store/login_throttle.go (unexported there).
func loginUserKey(normalized string) string {
	sum := sha256.Sum256([]byte("radex-login|" + normalized))
	return "u:" + hex.EncodeToString(sum[:16])
}

// sandboxDir accepts only a rig data dir under $TMPDIR.
func sandboxDir(dataDir string) (string, error) {
	if dataDir == "" {
		return "", errors.New("-data requis")
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		tmp = os.TempDir()
	}
	rel, err := filepath.Rel(tmp, abs)
	if err != nil || strings.HasPrefix(rel, "..") || !strings.Contains(abs, "radex-cross") {
		return "", fmt.Errorf("refusé : %s n'est pas un bac à sable du banc (sous $TMPDIR, radex-cross)", abs)
	}
	return abs, nil
}

func connect(ctx context.Context, dataDir string) (*pgx.Conn, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "postgres", "pg-credentials.json"))
	if err != nil {
		return nil, err
	}
	var creds struct {
		User     string `json:"user"`
		Password string `json:"password"`
		Port     int    `json:"port"`
	}
	if err := json.Unmarshal(raw, &creds); err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "postgres", User: url.UserPassword(creds.User, creds.Password),
		Host: "127.0.0.1:" + strconv.Itoa(creds.Port), Path: "/paiemaroc", RawQuery: "sslmode=disable&application_name=cross-sandboxadmin"}
	return pgx.Connect(ctx, u.String())
}
