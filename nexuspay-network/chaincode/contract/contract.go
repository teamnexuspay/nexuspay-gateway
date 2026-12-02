// SPDX-License-Identifier: Apache-2.0

// Package contract is the Fabric adapter of the nexuspay chaincode: each method reads the
// transaction context (MSP ID, transaction timestamp and ID, transient data), runs the logic
// through package api and emits the one chaincode event a transaction may carry.
package contract

import (
	"encoding/json"

	"github.com/hyperledger/fabric-chaincode-go/v2/shim"
	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/chaincode/api"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/chaincode/model"
)

// NexusPay is the chaincode.
type NexusPay struct {
	contractapi.Contract
}

func run(ctx contractapi.TransactionContextInterface, fn string, args ...string) (string, error) {
	stub := ctx.GetStub()
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return "", err
	}
	ts, err := stub.GetTxTimestamp()
	if err != nil {
		return "", err
	}
	transient, err := stub.GetTransient()
	if err != nil {
		return "", err
	}
	c := &model.Ctx{S: store{stub}, Now: ts.AsTime().UTC(), TxID: stub.GetTxID(), Caller: msp, Transient: transient}
	out, ev, err := api.Invoke(c, fn, args)
	if err != nil {
		return "", err
	}
	if ev != nil {
		b, err := json.Marshal(ev)
		if err != nil {
			return "", err
		}
		if err := stub.SetEvent(model.EventName, b); err != nil {
			return "", err
		}
	}
	return string(out), nil
}

// Configure records the caller's organisation as the hub; once, after deployment.
func (NexusPay) Configure(ctx contractapi.TransactionContextInterface) (string, error) {
	return run(ctx, "Configure")
}

// PutCountry adds or replaces a country's reference data (hub).
func (NexusPay) PutCountry(ctx contractapi.TransactionContextInterface, countryJSON string) (string, error) {
	return run(ctx, "PutCountry", countryJSON)
}

// PutFXP registers an FX provider (hub).
func (NexusPay) PutFXP(ctx contractapi.TransactionContextInterface, fxpJSON string) (string, error) {
	return run(ctx, "PutFXP", fxpJSON)
}

// PutFXPAccount records an FXP account at a SAP (hub).
func (NexusPay) PutFXPAccount(ctx contractapi.TransactionContextInterface, accountJSON string) (string, error) {
	return run(ctx, "PutFXPAccount", accountJSON)
}

// PutPSP onboards a PSP (its IPS or the hub).
func (NexusPay) PutPSP(ctx contractapi.TransactionContextInterface, pspJSON string) (string, error) {
	return run(ctx, "PutPSP", pspJSON)
}

// PublishRate stores the calling FXP's rate for a corridor.
func (NexusPay) PublishRate(ctx contractapi.TransactionContextInterface, rateJSON string) (string, error) {
	return run(ctx, "PublishRate", rateJSON)
}

// WithdrawRate expires the calling FXP's rate for a corridor.
func (NexusPay) WithdrawRate(ctx contractapi.TransactionContextInterface, corridorJSON string) (string, error) {
	return run(ctx, "WithdrawRate", corridorJSON)
}

// CreateQuotes computes and stores quotes (source IPS, for its PSP).
func (NexusPay) CreateQuotes(ctx contractapi.TransactionContextInterface, requestJSON string) (string, error) {
	return run(ctx, "CreateQuotes", requestJSON)
}

// SubmitPayment takes the source pacs.008 from the transient field "pacs008".
func (NexusPay) SubmitPayment(ctx contractapi.TransactionContextInterface) (string, error) {
	return run(ctx, "SubmitPayment")
}

// RecordStatus takes the destination pacs.002 from the transient field "pacs002".
func (NexusPay) RecordStatus(ctx contractapi.TransactionContextInterface) (string, error) {
	return run(ctx, "RecordStatus")
}

// SubmitLookup takes the source acmt.023 from the transient field "acmt023".
func (NexusPay) SubmitLookup(ctx contractapi.TransactionContextInterface) (string, error) {
	return run(ctx, "SubmitLookup")
}

// RecordLookupReport takes the destination acmt.024 from the transient field "acmt024".
func (NexusPay) RecordLookupReport(ctx contractapi.TransactionContextInterface) (string, error) {
	return run(ctx, "RecordLookupReport")
}

// GetLookup returns a lookup's public record.
func (NexusPay) GetLookup(ctx contractapi.TransactionContextInterface, verificationID string) (string, error) {
	return run(ctx, "GetLookup", verificationID)
}

// ExpireDue applies the 60-second window to payments past their deadline (hub).
func (NexusPay) ExpireDue(ctx contractapi.TransactionContextInterface, limit string) (string, error) {
	return run(ctx, "ExpireDue", limit)
}

// GetCountry returns one country.
func (NexusPay) GetCountry(ctx contractapi.TransactionContextInterface, code string) (string, error) {
	return run(ctx, "GetCountry", code)
}

// ListCountries returns all countries.
func (NexusPay) ListCountries(ctx contractapi.TransactionContextInterface) (string, error) {
	return run(ctx, "ListCountries")
}

// GetQuote returns a stored quote.
func (NexusPay) GetQuote(ctx contractapi.TransactionContextInterface, quoteID string) (string, error) {
	return run(ctx, "GetQuote", quoteID)
}

// GetFeeFormula returns the destination PSP fee formula.
func (NexusPay) GetFeeFormula(ctx contractapi.TransactionContextInterface, country, currency string) (string, error) {
	return run(ctx, "GetFeeFormula", country, currency)
}

// GetOutbound returns a message waiting for the caller in its private data collection.
func (NexusPay) GetOutbound(ctx contractapi.TransactionContextInterface, msgID string) (string, error) {
	return run(ctx, "GetOutbound", msgID)
}

// GetPayment returns a payment's public record.
func (NexusPay) GetPayment(ctx contractapi.TransactionContextInterface, uetr string) (string, error) {
	return run(ctx, "GetPayment", uetr)
}

// store adapts the Fabric stub to model.Store.
type store struct{ stub shim.ChaincodeStubInterface }

func (s store) GetState(k string) ([]byte, error)          { return s.stub.GetState(k) }
func (s store) PutState(k string, v []byte) error          { return s.stub.PutState(k, v) }
func (s store) DelState(k string) error                    { return s.stub.DelState(k) }
func (s store) GetPrivateData(c, k string) ([]byte, error) { return s.stub.GetPrivateData(c, k) }
func (s store) PutPrivateData(c, k string, v []byte) error { return s.stub.PutPrivateData(c, k, v) }
func (s store) CreateCompositeKey(t string, a []string) (string, error) {
	return s.stub.CreateCompositeKey(t, a)
}

func (s store) ByPartialKey(t string, a []string, limit int) ([]model.KV, error) {
	it, err := s.stub.GetStateByPartialCompositeKey(t, a)
	if err != nil {
		return nil, err
	}
	defer it.Close()
	var out []model.KV
	for it.HasNext() {
		if limit > 0 && len(out) == limit {
			break
		}
		kv, err := it.Next()
		if err != nil {
			return nil, err
		}
		out = append(out, model.KV{Key: kv.Key, Value: kv.Value})
	}
	return out, nil
}
