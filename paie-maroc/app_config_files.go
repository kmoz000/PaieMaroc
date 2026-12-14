package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pointerservice"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Configuration kept in files of the data folder rather than in PostgreSQL.
// Every backup (manual, relay — daily automatic included —, safety copy
// before a restore, pre-update) carries them in its header and a
// restore writes them back, so « Sauvegarder » covers the whole configuration:
//
//   - signature-templates.json  modèles de signature (Signer un document)
//   - printing.json             imprimante par défaut
//   - pointer-connectivity.json réseau des pointeuses (hook ADMS, WireGuard)
//     WITHOUT the WireGuard private and pre-shared keys: they stay on this
//     machine and are kept on restore (pointerservice.MergeSecrets).
//
// Not included on purpose: relay/identity.json (sync identity and keys),
// pg-credentials.json (database password), the updater and telemetry state
// (per machine).
const (
	configSignatureTemplates = "signature-templates.json"
	configPrinting           = "printing.json"
	configPointer            = "pointer-connectivity.json"
)

func (app *App) configFilePath(name string) string {
	switch name {
	case configSignatureTemplates:
		return app.signatureTemplatesPath
	case configPrinting:
		return app.printingConfigPath
	case configPointer:
		if app.pointerConfigPath != "" {
			return app.pointerConfigPath
		}
		if app.dbAppDir != "" {
			return filepath.Join(app.dbAppDir, configPointer)
		}
	}
	return ""
}

// collectConfigFiles reads the configuration files for a backup header.
func (app *App) collectConfigFiles() map[string]json.RawMessage {
	files := map[string]json.RawMessage{}
	for _, name := range []string{configSignatureTemplates, configPrinting, configPointer} {
		path := app.configFilePath(name)
		if path == "" {
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil || !json.Valid(content) {
			continue
		}
		if name == configPointer {
			var config pointerservice.Config
			if json.Unmarshal(content, &config) != nil {
				continue
			}
			config.WireGuard.PrivateKey, config.WireGuard.PresharedKey = "", ""
			if content, err = json.Marshal(config); err != nil {
				continue
			}
		}
		files[name] = json.RawMessage(content)
	}
	return files
}

// attachConfigFiles makes every backup of database carry the config files.
// It is the hook run on every newly opened database, so it also installs
// the matricule installation-code guard (app_numbering.go).
func (app *App) attachConfigFiles(database *store.Store) {
	if database != nil {
		database.SetConfigFiles(app.collectConfigFiles)
	}
	app.attachInstallationGuard(database)
}

// restoreConfigFiles writes back the configuration files of a restored
// backup. Unknown names are ignored; the time-clock network keeps this
// machine's WireGuard keys and is applied at once.
func (app *App) restoreConfigFiles(files map[string]json.RawMessage) error {
	var problems []string
	for name, content := range files {
		path := app.configFilePath(name)
		if path == "" || !json.Valid(content) {
			continue
		}
		var err error
		if name == configPointer {
			err = app.restorePointerConfig(path, content)
		} else {
			err = writeFileAtomic(path, content)
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
		}
	}
	if len(problems) > 0 {
		return errors.New("configuration restaurée en partie (" + strings.Join(problems, " ; ") + ")")
	}
	return nil
}

// restorePointerConfig writes the restored time-clock network settings with
// THIS machine's WireGuard keys. If the current file cannot be read, nothing
// is written (the keys it may hold must never be lost). The settings are not
// applied live: they take effect at the next start, so a backup from another
// machine never opens a listener or a tunnel by surprise.
func (app *App) restorePointerConfig(path string, content []byte) error {
	var restored pointerservice.Config
	if err := json.Unmarshal(content, &restored); err != nil {
		return err
	}
	current, err := pointerservice.LoadConfig(path)
	if err != nil {
		return fmt.Errorf("configuration actuelle illisible, laissée telle quelle: %w", err)
	}
	restored = pointerservice.MergeSecrets(restored, current)
	if err := pointerservice.SaveConfig(path, restored); err != nil {
		return err
	}
	log.Println("pointeuses: configuration réseau restaurée (appliquée au prochain démarrage)")
	return nil
}

func writeFileAtomic(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
