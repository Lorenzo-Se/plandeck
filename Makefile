.PHONY: web build test release

web:
	npm --prefix web ci
	npm --prefix web run build
	touch web/dist/.gitkeep

build: web
	go build -o plandeck .

test:
	go test ./...

# make release VERSION=v0.1.0 → dist/plandeck-v0.1.0-darwin-arm64.tar.gz for the GitHub release and the Homebrew formula,
# dist/plandeck-v0.1.0-windows-{amd64,arm64}.zip for the GitHub release and winget
release: web
	@test -n "$(VERSION)" || { echo "usage: make release VERSION=v0.1.0" >&2; exit 1; }
	rm -rf dist/plandeck-$(VERSION) dist/windows-*
	mkdir -p dist/plandeck-$(VERSION)
	GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/plandeck-$(VERSION)/plandeck .
	cp -R skills LICENSE README.md dist/plandeck-$(VERSION)/
	tar -czf dist/plandeck-$(VERSION)-darwin-arm64.tar.gz -C dist plandeck-$(VERSION)
	for arch in amd64 arm64; do \
		dir=dist/windows-$$arch/plandeck-$(VERSION); \
		mkdir -p $$dir && \
		GOOS=windows GOARCH=$$arch go build -trimpath -ldflags "-s -w" -o $$dir/plandeck.exe . && \
		cp -R skills LICENSE README.md $$dir/ && \
		rm -f dist/plandeck-$(VERSION)-windows-$$arch.zip && \
		(cd dist/windows-$$arch && zip -qr ../plandeck-$(VERSION)-windows-$$arch.zip plandeck-$(VERSION)) || exit 1; \
	done
	shasum -a 256 dist/plandeck-$(VERSION)-*
