BIN := podcast
CMD := .
VERSION_VAR := main.version

include mk/common.mk
include mk/go.mk

.PHONY: scenarios serve

serve: ## Serve output/ over HTTP for local feed testing (needs python3)
	cd output && python3 -m http.server 8080

qa: scenarios

scenarios: ## Check that every scenario in openspec/specs has a test, and that every @openspec reference resolves
	go test -count=1 -tags=openspec -run TestRepository ./internal/scenarios
