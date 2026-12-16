package main

// E2E test coordination over MCP (relay/PROTOCOL.md V3.3).
//
// Device side: runE2ETool runs one tool of the MCP registry, by name, with
// JSON arguments, for a test.step received while « Mode test e2e » is on.
// Only tools classified read or write run (never manage, SQL, file-dialog,
// excluded or coordinator tools), as the local administrator who turned
// test mode on, and every step is written to the MCP audit as "e2e:<tool>"
// with the coordinator's label as key name.
//
// Coordinator side: e2e_devices and e2e_step, for MCP keys with the write scope.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// e2eTool finds a tool allowed in test mode.
func e2eTool(name string) (mcpTool, error) {
	tools, err := buildMCPTools()
	if err != nil {
		return mcpTool{}, err
	}
	for _, entry := range tools {
		if entry.tool.Name != name {
			continue
		}
		// Exactly read or write: never manage (nor "full", which is no tool scope).
		if (entry.scope != mcpRead && entry.scope != mcpWrite) || mcpFileMethods[entry.method] {
			break
		}
		return entry, nil
	}
	return mcpTool{}, fmt.Errorf("outil %q non autorisé en mode test e2e (lecture et écriture seulement)", name)
}

// runE2ETool runs a tool for a coordinator and returns its JSON result
// (secrets removed), auditing the call.
func (app *App) runE2ETool(ctx context.Context, adminID int64, coordinator, name string, args json.RawMessage) ([]byte, error) {
	svc := app.mcp
	if svc == nil {
		svc = &mcpService{app: &App{appCore: app.appCore}}
	}
	if coordinator == "" {
		coordinator = "coordinateur e2e"
	}
	key := store.MCPKey{Name: coordinator, Scopes: []string{store.MCPScopeRead, store.MCPScopeWrite}, CreatedBy: adminID}
	started := time.Now()
	var value any
	entry, err := e2eTool(name)
	if err == nil {
		value, err = svc.callMethod(key, entry.method, args)
	}
	var clean []byte
	if err == nil {
		clean, err = scrubbedJSON(value)
	}
	audit := store.MCPAuditEntry{KeyName: coordinator, Tool: "e2e:" + name, OK: err == nil, DurationMs: time.Since(started).Milliseconds()}
	if err != nil {
		audit.Detail = usererr.Message(err)
	}
	if st, storeErr := svc.app.liveStore(); storeErr == nil {
		if auditErr := st.AppendMCPAudit(context.WithoutCancel(ctx), audit); auditErr != nil {
			log.Printf("mcp: journal e2e: %v", auditErr)
		}
	}
	if err != nil {
		return nil, errors.New(usererr.Message(err))
	}
	return clean, nil
}

// scrubbedJSON encodes a tool result without secrets (as audit() does).
func scrubbedJSON(value any) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(encoded, &generic); err != nil {
		return nil, err
	}
	return json.Marshal(scrubSecrets(generic))
}

type e2eStepInput struct {
	TargetKid string          `json:"targetKid"`
	Tool      string          `json:"tool"`
	Args      json.RawMessage `json:"args"`
	TimeoutMs int64           `json:"timeoutMs"`
}

// addE2ETools registers the coordinator tools (keys with the write scope).
func (svc *mcpService) addE2ETools(server *mcp.Server, key store.MCPKey) {
	server.AddTool(&mcp.Tool{Name: "e2e_devices", Description: "Test e2e : liste les appareils du groupe de synchronisation " +
		"dont le « Mode test e2e » est actif pour ce coordinateur (réponse à test.ping, ~3 s). [portée : écriture]",
		InputSchema: &jsonschema.Schema{Type: "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return svc.audit(ctx, key, "e2e_devices", func() (any, error) {
			return svc.app.e2eDevices(ctx, 3*time.Second)
		})
	})
	server.AddTool(&mcp.Tool{Name: "e2e_step", Description: "Test e2e : exécute un outil MCP de lecture ou d'écriture sur un appareil " +
		"du groupe (mode test e2e actif) et renvoie son résultat (8 Kio au plus). [portée : écriture]",
		InputSchema: &jsonschema.Schema{Type: "object", Required: []string{"targetKid", "tool"}, Properties: map[string]*jsonschema.Schema{
			"targetKid": {Type: "string", Description: "Identifiant (kid) de l'appareil, voir e2e_devices."},
			"tool":      {Type: "string", Description: "Nom de l'outil MCP (lecture ou écriture), ex. list_sites."},
			"args":      {Type: "object", Description: "Arguments de l'outil."},
			"timeoutMs": {Type: "integer", Description: "Attente maximale (défaut 30000, de 1000 à 120000)."},
		}}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return svc.audit(ctx, key, "e2e_step", func() (any, error) {
			var in e2eStepInput
			if err := json.Unmarshal(orEmpty(req.Params.Arguments), &in); err != nil {
				return nil, err
			}
			if in.TargetKid == "" || in.Tool == "" {
				return nil, errors.New("targetKid et tool sont requis")
			}
			timeout := time.Duration(in.TimeoutMs) * time.Millisecond
			if in.TimeoutMs <= 0 {
				timeout = 30 * time.Second
			}
			timeout = min(max(timeout, time.Second), 120*time.Second)
			return svc.app.e2eStepOn(ctx, in.TargetKid, in.Tool, in.Args, timeout)
		})
	})
}
