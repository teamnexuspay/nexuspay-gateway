// SPDX-License-Identifier: Apache-2.0

// Package api maps chaincode function names and string arguments to the logic in package model.
// The Fabric contract (package contract) and the gateways' in-memory test ledger both call
// Invoke, so the gateways are tested against exactly the functions the peers run.
package api

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/chaincode/model"
)

// Functions lists every chaincode function and whether it changes the ledger.
var Functions = map[string]bool{
	"Configure": true, "PutCountry": true, "PutFXP": true, "PutFXPAccount": true, "PutPSP": true,
	"PublishRate": true, "WithdrawRate": true, "CreateQuotes": true,
	"SubmitPayment": true, "RecordStatus": true, "ExpireDue": true,
	"SubmitLookup": true, "RecordLookupReport": true, "GetLookup": false,
	"GetCountry": false, "ListCountries": false, "GetQuote": false, "GetFeeFormula": false,
	"GetOutbound": false, "GetPayment": false,
}

// Invoke runs one function. It returns the response payload and the event to emit (nil if none).
func Invoke(c *model.Ctx, fn string, args []string) ([]byte, *model.Event, error) {
	arg := func(i int) (string, error) {
		if i >= len(args) {
			return "", fmt.Errorf("%w: %s needs %d argument(s)", model.ErrInvalid, fn, i+1)
		}
		return args[i], nil
	}
	decode := func(v any) error {
		s, err := arg(0)
		if err != nil {
			return err
		}
		return model.Decode(s, v)
	}
	var out any
	var err error
	switch fn {
	case "Configure":
		out, err = model.Configure(c)
	case "PutCountry":
		var k model.Country
		if err = decode(&k); err == nil {
			err = model.PutCountry(c, k)
		}
	case "PutFXP":
		var f model.FXP
		if err = decode(&f); err == nil {
			err = model.PutFXP(c, f)
		}
	case "PutFXPAccount":
		var a model.FXPAccount
		if err = decode(&a); err == nil {
			err = model.PutFXPAccount(c, a)
		}
	case "PutPSP":
		var p model.PSP
		if err = decode(&p); err == nil {
			err = model.PutPSP(c, p)
		}
	case "PublishRate":
		var r model.RateInput
		if err = decode(&r); err == nil {
			out, err = model.PublishRate(c, r)
		}
	case "WithdrawRate":
		var k model.Corridor
		if err = decode(&k); err == nil {
			out, err = model.WithdrawRate(c, k)
		}
	case "CreateQuotes":
		var q model.QuoteRequest
		if err = decode(&q); err == nil {
			out, err = model.CreateQuotes(c, q)
		}
	case "SubmitPayment":
		out, err = model.SubmitPayment(c)
	case "RecordStatus":
		out, err = model.RecordStatus(c)
	case "SubmitLookup":
		out, err = model.SubmitLookup(c)
	case "RecordLookupReport":
		out, err = model.RecordLookupReport(c)
	case "GetLookup":
		var s string
		if s, err = arg(0); err == nil {
			out, err = model.GetLookup(c, s)
		}
	case "ExpireDue":
		limit := 50
		if len(args) > 0 {
			if limit, err = strconv.Atoi(args[0]); err != nil {
				return nil, nil, fmt.Errorf("%w: limit", model.ErrInvalid)
			}
		}
		out, err = model.ExpireDue(c, limit)
	case "GetCountry":
		var s string
		if s, err = arg(0); err == nil {
			out, err = model.GetCountry(c, s)
		}
	case "ListCountries":
		out, err = model.ListCountries(c)
	case "GetQuote":
		var s string
		if s, err = arg(0); err == nil {
			out, err = model.GetQuote(c, s)
		}
	case "GetFeeFormula":
		var k, ccy string
		if k, err = arg(0); err == nil {
			if ccy, err = arg(1); err == nil {
				out, err = model.FeeFormula(c, k, ccy)
			}
		}
	case "GetOutbound":
		var s string
		if s, err = arg(0); err == nil {
			var b []byte
			if b, err = model.GetOutbound(c, s); err == nil {
				return b, nil, nil // raw XML
			}
		}
	case "GetPayment":
		var s string
		if s, err = arg(0); err == nil {
			out, err = model.GetPayment(c, s)
		}
	default:
		return nil, nil, fmt.Errorf("%w: unknown function %s", model.ErrInvalid, fn)
	}
	if err != nil {
		return nil, nil, err
	}
	var ev *model.Event
	if r, ok := out.(model.Result); ok && r.Event != nil && (len(r.Event.Deliveries) > 0 || len(r.Event.Notifications) > 0 || len(r.Event.Overdue) > 0) {
		ev = r.Event
	}
	if out == nil {
		return []byte("{}"), nil, nil
	}
	b, err := json.Marshal(out)
	return b, ev, err
}
