// SPDX-License-Identifier: Apache-2.0

// Package source is the Source Gateway module: the side of a NexusPay gateway that a Source IPS
// operator (and the FXPs) talk to.
//
//	M2  POST /v1/iso20022/pacs008                     Source IPS → gateway → SubmitPayment
//	    GET  /v1/quotes                               Source IPS (for its PSP) → CreateQuotes
//	    GET  /v1/fee-formulas/destination-agent-fee/{country}/{currency}
//	M8  POST /v1/rates, DELETE /v1/rates              FXP → PublishRate / WithdrawRate
//	M2  pacs.002 and admi.002 back to the Source IPS  from chaincode events (role "source")
//	    PAYMENT_COMPLETED to the FXP                  from chaincode events (spec 11.11)
//
// It shares nothing with the destination module except package core: the two meet only on the
// ledger, so either can be deployed alone.
package source

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/chaincode/model"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/gateway/core"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/nexus/iso"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/nexus/xsd"
)

// Module is the Source Gateway.
type Module struct {
	L       core.Ledger
	Dir     *core.Directory
	Deliver *core.Deliverer
	Log     *slog.Logger
	Now     func() time.Time
}

// Routes registers the module's endpoints.
func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/iso20022/pacs008", m.Dir.Require(m.pacs008, core.RoleSource))
	mux.HandleFunc("GET /v1/quotes", m.Dir.Require(m.quotes, core.RoleSource))
	mux.HandleFunc("GET /v1/fee-formulas/destination-agent-fee/{country}/{currency}", m.Dir.Require(m.feeFormula, core.RoleSource))
	mux.HandleFunc("POST /v1/rates", m.Dir.Require(m.publishRate, core.RoleFXP))
	mux.HandleFunc("DELETE /v1/rates", m.Dir.Require(m.withdrawRate, core.RoleFXP))
}

// pacs008 takes the Source IPS's payment. The XML is schema-checked here (400 if invalid, so a
// malformed message never reaches the ledger); the business rules run in the chaincode, and
// 202 is returned once the transaction is committed. The outcome comes back as pacs.002 (or
// admi.002) on the IPS's own endpoint.
func (m *Module) pacs008(w http.ResponseWriter, r *http.Request) {
	b, ok := core.ReadXML(w, r)
	if !ok {
		return
	}
	root, err := xsd.Validate(xsd.Pacs008In, b)
	if err != nil {
		core.APIError(w, http.StatusBadRequest, "TE001", "INVALID_REQUEST", err.Error())
		return
	}
	ref := iso.ReadPacs008(root).MsgID
	if _, err := m.L.Submit(r.Context(), core.Caller(r).MSP, "SubmitPayment", nil,
		map[string][]byte{model.TransientKey("pacs.008"): b}); err != nil {
		if core.IsInvalid(err) || core.IsForbidden(err) {
			core.LedgerError(w, err)
			return
		}
		m.Log.Error("SubmitPayment failed", "msgId", ref, "err", err)
		core.APIError(w, http.StatusServiceUnavailable, "TE099", "SERVICE_UNAVAILABLE", "the ledger is unavailable; send again (Message IDs are deduplicated)")
		return
	}
	core.Accepted(w, ref)
}

// QuoteView is one quote in the Quotes API shape (spec 11.8.3).
type QuoteView struct {
	QuoteID        string         `json:"quoteId"`
	Issued         string         `json:"issuedDateTime"`
	Expiry         string         `json:"expiryDateTime"`
	FXPIDType      string         `json:"fxpFinInstIdType"`
	FXPID          string         `json:"fxpFinInstId"`
	Rate           string         `json:"exchangeRate"`
	DebtorAgent    map[string]any `json:"debtorAgent"`
	IntrmyAgt1     iso.Agent      `json:"intermediaryAgent1"`
	IntrmyAgt1Acct iso.Account    `json:"intermediaryAgent1Account"`
	IntrmyAgt2     iso.Agent      `json:"intermediaryAgent2"`
	IntrmyAgt2Acct iso.Account    `json:"intermediaryAgent2Account"`
	CreditorAgent  map[string]any `json:"creditorAgent"`
}

func idType(a iso.Agent) string {
	switch {
	case a.BIC != "":
		return "BICFI"
	case a.LEI != "":
		return "LEI"
	}
	return "OTHER"
}

// ToView converts a ledger quote to the API shape.
func ToView(q model.Quote) QuoteView {
	a := q.Amounts
	return QuoteView{QuoteID: q.QuoteID, Issued: q.Issued.UTC().Format("2006-01-02T15:04:05.000Z"), Expiry: q.Expiry.UTC().Format("2006-01-02T15:04:05.000Z"),
		FXPIDType: idType(q.FXPAgent), FXPID: q.FXPAgent.ID(), Rate: a.Rate,
		DebtorAgent: map[string]any{"interbankSettlementAmount": map[string]any{"currency": a.SourceCurrency, "amount": a.SourceInterbank, "cappedToMaxAmount": q.Capped}},
		IntrmyAgt1:  q.IntrmyAgt1, IntrmyAgt1Acct: q.IntrmyAgt1Acct, IntrmyAgt2: q.IntrmyAgt2, IntrmyAgt2Acct: q.IntrmyAgt2Acct,
		CreditorAgent: map[string]any{
			"interbankSettlementAmount": map[string]string{"currency": a.DestinationCurrency, "amount": a.DestInterbank},
			"chargesAmount":             map[string]string{"currency": a.DestinationCurrency, "amount": a.DestinationFee},
			"creditorAccountAmount":     a.Credited,
		}}
}

// quotes answers GET /v1/quotes. Quotes are written to the ledger (so the payment can be checked
// against them), hence a submitted transaction rather than a query.
func (m *Module) quotes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := model.QuoteRequest{Corridor: model.Corridor{SourceCountry: q.Get("sourceCountry"), SourceCurrency: q.Get("sourceCurrency"),
		DestinationCountry: q.Get("destinationCountry"), DestinationCurrency: q.Get("destinationCurrency")},
		AmountCurrency: q.Get("amountCurrency"), Amount: q.Get("amount")}
	psp, ok := agentFrom(q)
	if !ok {
		core.APIError(w, http.StatusBadRequest, "TE001", "INVALID_REQUEST", "finInstIdType (BICFI, LEI or OTHER) and finInstId are required")
		return
	}
	req.SourcePSP = psp
	arg, _ := json.Marshal(req)
	b, err := m.L.Submit(r.Context(), core.Caller(r).MSP, "CreateQuotes", []string{string(arg)}, nil)
	if err != nil {
		core.LedgerError(w, err)
		return
	}
	var resp model.QuoteResponse
	if err := json.Unmarshal(b, &resp); err != nil {
		core.LedgerError(w, err)
		return
	}
	out := map[string]any{"quoteRequestId": resp.RequestID, "sourceCountry": req.SourceCountry, "sourceCurrency": req.SourceCurrency,
		"destinationCountry": req.DestinationCountry, "destinationCurrency": req.DestinationCurrency,
		"amountCurrency": req.AmountCurrency, "amount": req.Amount}
	views := []QuoteView{}
	for _, x := range resp.Quotes {
		views = append(views, ToView(x))
	}
	out["quotes"] = views
	core.JSON(w, http.StatusOK, out)
}

func agentFrom(q url.Values) (iso.Agent, bool) {
	id := q.Get("finInstId")
	if id == "" {
		return iso.Agent{}, false
	}
	switch q.Get("finInstIdType") {
	case "BICFI":
		return iso.Agent{BIC: id}, true
	case "LEI":
		return iso.Agent{LEI: id}, true
	case "OTHER":
		return iso.Agent{MmbID: id}, true
	}
	return iso.Agent{}, false
}

func (m *Module) feeFormula(w http.ResponseWriter, r *http.Request) {
	b, err := m.L.Evaluate(r.Context(), core.Caller(r).MSP, "GetFeeFormula", r.PathValue("country"), r.PathValue("currency"))
	if err != nil {
		core.LedgerError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

func (m *Module) publishRate(w http.ResponseWriter, r *http.Request)  { m.rateTx(w, r, "PublishRate") }
func (m *Module) withdrawRate(w http.ResponseWriter, r *http.Request) { m.rateTx(w, r, "WithdrawRate") }

// rateTx passes the FXP's JSON body to the chaincode, which validates it strictly. In phase 1 a
// rate is keyed by corridor (source/destination country and currency); phase 3 adds the spec's
// intermediary-agent account form and DELETE by rate ID.
func (m *Module) rateTx(w http.ResponseWriter, r *http.Request, fn string) {
	body, err := readJSON(w, r)
	if err != nil {
		core.APIError(w, http.StatusBadRequest, "TE001", "INVALID_REQUEST", err.Error())
		return
	}
	b, err := m.L.Submit(r.Context(), core.Caller(r).MSP, fn, []string{string(body)}, nil)
	if err != nil {
		core.LedgerError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

func readJSON(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&raw); err != nil {
		return nil, errors.New("body must be a JSON object")
	}
	return raw, nil
}

// Run follows the chaincode events and delivers what is addressed to the source side.
func (m *Module) Run(ctx context.Context, checkpoint string) {
	core.RunEvents(ctx, m.L, checkpoint, m.Log, func(ev model.Event) error { return m.Handle(ctx, ev) })
}

// Handle delivers one event's source-side messages and FXP notifications. A refusal by the
// receiver (4xx) is logged and not retried; anything else is retried by RunEvents.
func (m *Module) Handle(ctx context.Context, ev model.Event) error {
	for _, d := range ev.Deliveries {
		if d.Role != "source" {
			continue
		}
		o, ok := m.Dir.Org(d.To)
		if !ok || !o.Has(core.RoleSource) {
			continue // another gateway serves this IPS
		}
		xml, err := m.L.Evaluate(ctx, o.MSP, "GetOutbound", d.Key)
		if err != nil {
			return err
		}
		if err := m.Deliver.ISO(ctx, o, d.Kind, xml); err != nil {
			if !permanent(err) {
				return err
			}
			m.Log.Error("source IPS refused a message", "to", o.MSP, "kind", d.Kind, "msgId", d.Key, "uetr", d.UETR, "err", err)
			continue
		}
		m.Log.Info("delivered", "to", o.MSP, "kind", d.Kind, "msgId", d.Key, "uetr", d.UETR)
	}
	for _, n := range ev.Notifications {
		o, ok := m.Dir.Org(n.FXP)
		if !ok || !o.Has(core.RoleFXP) {
			continue
		}
		body := core.PaymentCompleted{EventType: "PAYMENT_COMPLETED", EventTime: m.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
			UETR: n.UETR, CompletedAt: n.CompletedAt, Rate: n.Rate, RateID: n.RateID,
			Source:      core.CallbackParty{Currency: n.SourceCurrency, Amount: n.SourceAmount, PSPID: n.SourcePSP},
			Destination: core.CallbackParty{Currency: n.DestinationCurrency, Amount: n.DestinationAmount, PSPID: n.DestinationPSP}}
		if err := m.Deliver.NotifyFXP(ctx, o, body, m.Now()); err != nil {
			if !permanent(err) {
				return err
			}
			m.Log.Error("FXP refused a payment notification", "fxp", o.MSP, "uetr", n.UETR, "err", err)
		}
	}
	return nil
}

func permanent(err error) bool {
	var p core.Permanent
	return errors.As(err, &p)
}
