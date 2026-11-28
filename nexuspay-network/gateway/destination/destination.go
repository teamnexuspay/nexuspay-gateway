// SPDX-License-Identifier: Apache-2.0

// Package destination is the Destination Gateway module: the side of a NexusPay gateway that a
// Destination IPS operator talks to, and the keeper of the 60-second window.
//
//	M4  transformed pacs.008 to the Destination IPS          from chaincode events (role "destination")
//	M4  POST /v1/iso20022/pacs002                            Destination IPS → RecordStatus
//	M4  camt.056 (DS24) on timeout, leg-5 pacs.002 ACCC       from chaincode events
//	    the window timer: ExpireDue every second (hub identity)
//
// It shares nothing with the source module except package core.
package destination

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/chaincode/model"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/gateway/core"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/nexus/iso"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/nexus/xsd"
)

// Module is the Destination Gateway.
type Module struct {
	L       core.Ledger
	Dir     *core.Directory
	Deliver *core.Deliverer
	Log     *slog.Logger
	// HubMSP is the operator identity that runs the timers; empty disables them (run them in at
	// least one destination gateway deployment).
	HubMSP   string
	Interval time.Duration
}

// Routes registers the module's endpoints.
func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/iso20022/pacs002", m.Dir.Require(m.pacs002, core.RoleDestination))
}

// pacs002 takes the Destination IPS's answer to a pacs.008 this gateway delivered. The chaincode
// matches it to the payment, applies first-response-wins and the 60-second rule, and releases
// the pacs.002 to the source side.
func (m *Module) pacs002(w http.ResponseWriter, r *http.Request) {
	b, ok := core.ReadXML(w, r)
	if !ok {
		return
	}
	root, err := xsd.Validate(xsd.Pacs002In, b)
	if err != nil {
		core.APIError(w, http.StatusBadRequest, "TE001", "INVALID_REQUEST", err.Error())
		return
	}
	ref := iso.ReadPacs002(root).MsgID
	if _, err := m.L.Submit(r.Context(), core.Caller(r).MSP, "RecordStatus", nil,
		map[string][]byte{model.TransientKey("pacs.002"): b}); err != nil {
		if core.IsInvalid(err) || core.IsForbidden(err) {
			core.LedgerError(w, err)
			return
		}
		m.Log.Error("RecordStatus failed", "msgId", ref, "err", err)
		core.APIError(w, http.StatusServiceUnavailable, "TE099", "SERVICE_UNAVAILABLE", "the ledger is unavailable; send again")
		return
	}
	core.Accepted(w, ref)
}

// Run follows the chaincode events and, if HubMSP is set, runs the window timer.
func (m *Module) Run(ctx context.Context, checkpoint string) {
	if m.HubMSP != "" {
		go m.timer(ctx)
	}
	core.RunEvents(ctx, m.L, checkpoint, m.Log, func(ev model.Event) error { return m.Handle(ctx, ev) })
}

// timer calls ExpireDue every Interval. The chaincode compares deadlines with the transaction's
// own timestamp, so the outcome does not depend on this clock. Several gateways may run it:
// concurrent calls touching the same payment conflict at commit and only one takes effect.
func (m *Module) timer(ctx context.Context) {
	iv := m.Interval
	if iv <= 0 {
		iv = time.Second
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for i := 0; i < 20; i++ { // drain a backlog in batches of 50
			b, err := m.L.Submit(ctx, m.HubMSP, "ExpireDue", []string{"50"}, nil)
			if err != nil {
				if ctx.Err() == nil {
					m.Log.Warn("ExpireDue failed", "err", err)
				}
				break
			}
			var res model.Result
			if json.Unmarshal(b, &res) != nil || res.Status != "50" {
				break
			}
		}
	}
}

// Handle delivers one event's destination-side messages.
func (m *Module) Handle(ctx context.Context, ev model.Event) error {
	for _, u := range ev.Overdue {
		m.Log.Warn("NORM payment past its window: flagged for investigation", "uetr", u)
	}
	for _, d := range ev.Deliveries {
		if d.Role != "destination" {
			continue
		}
		o, ok := m.Dir.Org(d.To)
		if !ok || !o.Has(core.RoleDestination) {
			continue
		}
		xml, err := m.L.Evaluate(ctx, o.MSP, "GetOutbound", d.Key)
		if err != nil {
			return err
		}
		if err := m.Deliver.ISO(ctx, o, d.Kind, xml); err != nil {
			var p core.Permanent
			if !errors.As(err, &p) {
				return err
			}
			m.Log.Error("destination IPS refused a message", "to", o.MSP, "kind", d.Kind, "msgId", d.Key, "uetr", d.UETR, "err", err)
			continue
		}
		m.Log.Info("delivered", "to", o.MSP, "kind", d.Kind, "msgId", d.Key, "uetr", d.UETR)
	}
	return nil
}
