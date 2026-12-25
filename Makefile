BIN := podcast
CMD := .
VERSION_VAR := main.version

include mk/common.mk
include mk/go.mk

.PHONY: serve

serve: ## Serve output/ over HTTP for local feed testing (needs python3)
	cd output && python3 -m http.server 8080
