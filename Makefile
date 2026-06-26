# Makefile for MyMusicWebsite

# Default target, reserved for future compilation steps.
default:
	@echo "The default target is currently empty. Use 'make generate' to generate API clients or 'make install-tools' to install tools."

.PHONY: default install-tools generate-backend generate-frontend generate clean

# ==============================================================================
# TOOL INSTALLATION
# ==============================================================================

# Installs the openapi-generator-cli tool using npm in the 'Web' directory.
# This tool is required for generating client code from the OpenAPI specification.
install-tools:
	@echo ">>> Installing OpenAPI generator tools..."
	(cd Web && npm install @openapitools/openapi-generator-cli)

# ==============================================================================
# CODE GENERATION
# ==============================================================================

# Generates the Go client code from the openapi.yaml specification.
# The generated code will be placed in the 'Go/api' directory.
generate-backend:
	@echo ">>> Generating Go backend code..."
	(cd Web && npx @openapitools/openapi-generator-cli generate -i ../openapi.yaml -g go -o ../Go/api --additional-properties=packageName=api)

# Generates the TypeScript Axios client for the frontend.
# The generated code will be located in 'Web/src/api'.
generate-frontend:
	@echo ">>> Generating TypeScript frontend code..."
	(cd Web && npx @openapitools/openapi-generator-cli generate -i ../openapi.yaml -g typescript-axios -o src/api)

# A convenience target to generate code for all services (backend and frontend).
generate: generate-backend generate-frontend

# ==============================================================================
# CLEANUP
# ==============================================================================

# Removes all auto-generated code, providing a clean slate.
clean:
	@echo ">>> Cleaning generated API files..."
	rm -rf Go/api
	rm -rf Web/src/api
