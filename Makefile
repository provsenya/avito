generate:
	go generate ./internal/...
	go tool oapi-codegen -generate types,chi-server \
      -include-operation-ids createTrip,getTrip,finishTrip,health,ready,createTripPosition,listTripPositions \
      -package api -o api/api.gen.go \
      contracts/trip-service.openapi.yaml
	protoc --plugin=protoc-gen-go="$$(go tool -n protoc-gen-go)" --plugin=protoc-gen-go-grpc="$$(go tool -n protoc-gen-go-grpc)" \
	  --go_out=internal/generated --go_opt=paths=source_relative \
	  --go-grpc_out=internal/generated --go-grpc_opt=paths=source_relative \
	  --go_opt=Mpush/v1/push.proto=github.com/provsenya/avito/internal/generated/push/v1 \
	  --go-grpc_opt=Mpush/v1/push.proto=github.com/provsenya/avito/internal/generated/push/v1 \
	  -I contracts/proto contracts/proto/trip/v1/trip_service.proto contracts/proto/push/v1/push.proto

migrate:
	@. ./.env; go tool goose -dir migrations postgres "$$DATABASE_URL" up

migrate-down:
	@. ./.env; go tool goose -dir migrations postgres "$$DATABASE_URL" down

migrate-status:
	@. ./.env; go tool goose -dir migrations postgres "$$DATABASE_URL" status

run:
	@set -a; . ./.env.example; . ./.env; set +a; go run ./cmd/trip-service
.PHONY: generate migrate migrate-down migrate-status run test test-integration lint

test:
	go test -race -count=2 -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

test-integration:
	@set -a; . ./.env.example; . ./.env; set +a; go test -race -count=2 -tags=integration ./internal/repository/... ./internal/consumer/... ./internal/worker/outbox

lint:
	go tool golangci-lint run
