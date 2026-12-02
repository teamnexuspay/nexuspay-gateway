# The nexuspay chaincode as a service (Drunix ccaas builder). At the module root so that
# drunix-network/test-network's `network.sh deployCCAAS -ccp nexuspay-network` can build it.
FROM golang:1.24 AS build
WORKDIR /src
COPY go.mod go.sum* ./
COPY . .
RUN go mod tidy && CGO_ENABLED=0 go build -trimpath -o /out/chaincode ./cmd/chaincode

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/chaincode /chaincode
ARG CC_SERVER_PORT=9999
ENV CHAINCODE_SERVER_ADDRESS=0.0.0.0:${CC_SERVER_PORT}
EXPOSE ${CC_SERVER_PORT}
ENTRYPOINT ["/chaincode"]
