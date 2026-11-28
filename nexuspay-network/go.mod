module github.com/teamnexuspay/nexuspay-gateway/nexuspay-network

go 1.24

// go.sum is created by the first `go mod tidy` with network access (the Dockerfiles run it);
// commit it once generated. The packages under nexus/, chaincode/model, chaincode/api and
// gateway/{core,source,destination,e2e} need none of these and test offline.
require (
	github.com/hyperledger/fabric-chaincode-go/v2 v2.0.0
	github.com/hyperledger/fabric-contract-api-go/v2 v2.2.0
	github.com/hyperledger/fabric-gateway v1.7.0
	google.golang.org/grpc v1.70.0
)
