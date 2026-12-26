# Bègles Watchdog - Maintenance Makefile

.PHONY: build build-frontend verify-frontend preflight deploy test logs-orchestrator logs-worker logs-publisher logs-notifier logs-validator logs-aggregator clean update-data

LDFLAGS = -ldflags="-s -w"

# --- Déploiement ---
build:
	mkdir -p dist
	# Orchestrator
	cd lambdas/orchestrator && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/orchestrator && zip -j ../../dist/orchestrator.zip bootstrap && rm bootstrap
	# Worker
	cd lambdas/worker && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags pdfium $(LDFLAGS) -o bootstrap .
	cd lambdas/worker && zip -j ../../dist/worker.zip bootstrap && rm bootstrap
	# Aggregator
	cd lambdas/aggregator && go mod tidy && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/aggregator && zip -j ../../dist/aggregator.zip bootstrap && rm bootstrap
	# Publisher
	cd lambdas/publisher && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/publisher && zip -j ../../dist/publisher.zip bootstrap && rm bootstrap
	# SubscribeFunction
	cd lambdas/subscriber && go mod tidy && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/subscriber && zip -j ../../dist/subscriber.zip bootstrap && rm bootstrap
	# ContactFunction
	cd lambdas/contact && go mod tidy && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/contact && zip -j ../../dist/contact.zip bootstrap && rm bootstrap
	# Confirmer
	cd lambdas/confirmer && go mod tidy && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/confirmer && zip -j ../../dist/confirmer.zip bootstrap && rm bootstrap
	# Notifier
	cd lambdas/notifier && go mod tidy && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/notifier && zip -j ../../dist/notifier.zip bootstrap && rm bootstrap
	# Brevo campaign webhook
	cd lambdas/brevo-webhook && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/brevo-webhook && zip -j ../../dist/brevo-webhook.zip bootstrap && rm bootstrap
	# Validator
	cd lambdas/validator && go mod tidy && GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o bootstrap .
	cd lambdas/validator && zip -j ../../dist/validator.zip bootstrap && rm bootstrap

build-frontend:
	cd frontend && npm run build

verify-frontend:
	@for f in frontend/index.html frontend/app.js frontend/style.css frontend/merci.html; do \
		if [ ! -s "$$f" ]; then \
			echo "ERROR: $$f is missing or empty — aborting" >&2 ; \
			exit 1 ; \
		fi ; \
	done
	@echo "Frontend assets verified."

preflight: verify-frontend
	@if [ -z "$$ACM_CERTIFICATE_ARN" ]; then \
		echo "ERROR: ACM_CERTIFICATE_ARN is not set — refusing to deploy CDK." >&2 ; \
		echo "       Export it: export ACM_CERTIFICATE_ARN=arn:aws:acm:us-east-1:..." >&2 ; \
		exit 1 ; \
	fi
	@echo "Preflight OK — ACM_CERTIFICATE_ARN is set, frontend assets present."

deploy: preflight build
	cd cdk && cdk deploy --require-approval never

# --- Tests & Diagnostics ---
test:
	@for dir in lambdas/*/ scripts/localtest/ ; do \
		if [ -f "$${dir}go.mod" ]; then \
			echo "Testing $$dir..." ; \
			(cd $$dir && env -u WATCHDOG_LIVE_FACTCHECK -u WATCHDOG_LIVE_RECENT_COUNCIL \
				-u WATCHDOG_GEMINI_EVAL go test -race ./...) || exit $$?; \
		fi \
	done

LOG_TARGETS = logs-orchestrator logs-worker logs-publisher logs-notifier logs-validator logs-aggregator

$(LOG_TARGETS): logs-%:
	@component=$$(printf '%s' "$*" | awk '{print toupper(substr($$0, 1, 1)) substr($$0, 2)}') && \
	function_name=$$(aws lambda list-functions \
		--query "Functions[?starts_with(FunctionName, 'WatchdogStack-$$component')].FunctionName" --output text) && \
	set -- $$function_name && \
	if [ "$$#" -ne 1 ] || [ "$$1" = "None" ]; then \
		echo "Expected one WatchdogStack function for $$component" >&2; exit 1; \
	fi && \
	aws logs tail "/aws/lambda/$$1" --follow

update-data:
	aws lambda invoke --function-name $$(aws lambda list-functions --query "Functions[?contains(FunctionName, 'Orchestrator')].FunctionName" --output text | head -n 1) response.json
	@cat response.json

clean:
	rm -rf dist
	rm -f response.json
