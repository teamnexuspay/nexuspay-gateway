// SPDX-License-Identifier: Apache-2.0

package core

import (
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/chaincode/model"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/nexus/money"
)

// CountryView is the Countries API response (spec 11.8.2). Phase 3 adds required message
// elements, address types and financial institutions.
type CountryView struct {
	CountryCode string         `json:"countryCode"`
	Name        string         `json:"name"`
	Currencies  []CurrencyView `json:"currencies"`
	Priorities  []string       `json:"supportedInstructionPriorities"`
	SLA         map[string]int `json:"sla"`
}

// CurrencyView is one currency of a country.
type CurrencyView struct {
	Code          string `json:"currencyCode"`
	DecimalPlaces int    `json:"decimalPlaces"`
	MaxAmount     string `json:"maxAmount,omitempty"`
	MinAmount     string `json:"minAmount,omitempty"`
}

func countryView(k model.Country) CountryView {
	v := CountryView{CountryCode: k.Code, Name: k.Name, Priorities: []string{"NORM"},
		SLA: map[string]int{"normalPaymentMaxExecutionTimeout": int(k.Timeout(false).Seconds())}}
	if k.HighPriority {
		v.Priorities = append(v.Priorities, "HIGH")
		v.SLA["highPaymentMaxExecutionTimeout"] = int(k.Timeout(true).Seconds())
	}
	for _, c := range k.Currencies {
		v.Currencies = append(v.Currencies, CurrencyView{Code: c, DecimalPlaces: money.Decimals(c), MaxAmount: k.MaxAmount[c], MinAmount: k.MinAmount[c]})
	}
	return v
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

func (s *Shared) countries(w http.ResponseWriter, r *http.Request) {
	b, err := s.L.Evaluate(r.Context(), Caller(r).MSP, "ListCountries")
	if err != nil {
		LedgerError(w, err)
		return
	}
	var ks []model.Country
	if err := json.Unmarshal(b, &ks); err != nil {
		LedgerError(w, err)
		return
	}
	out := []CountryView{}
	for _, k := range ks {
		out = append(out, countryView(k))
	}
	JSON(w, http.StatusOK, out)
}

func (s *Shared) country(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if !countryCode.MatchString(code) {
		APIError(w, http.StatusBadRequest, "TE001", "INVALID_REQUEST", "countryCode must be two uppercase letters")
		return
	}
	b, err := s.L.Evaluate(r.Context(), Caller(r).MSP, "GetCountry", code)
	if err != nil {
		LedgerError(w, err)
		return
	}
	var k model.Country
	if err := json.Unmarshal(b, &k); err != nil {
		LedgerError(w, err)
		return
	}
	JSON(w, http.StatusOK, countryView(k))
}
