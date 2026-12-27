.PHONY: all build vet test test-short cover bench lint lint-bsd cross cross-bsd cross-android dist js-check check-imports fmt tidy demo demo-apk demo-pack clean cmd-build cmd-vet cmd-test cmd-lint fcm-build fcm-test update-build update-test

all: build vet test check-imports cross cross-android js-check cmd-build cmd-vet cmd-test

build:
	go build ./...

vet:
	go vet ./...

test:
	go test -timeout 180s ./...

test-short:
	go test -short ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

bench:
	go test -short -run '^$$' -bench . -benchtime=1x .

lint:
	golangci-lint run ./...

lint-bsd:
	CGO_ENABLED=0 GOOS=freebsd golangci-lint run ./...
	CGO_ENABLED=0 GOOS=netbsd golangci-lint run ./...

# The ./cmd build tool is its own Go module (cmd/go.mod) so its dependencies
# (nFPM, ...) do not leak into the appkit library module.
cmd-build:
	cd cmd && go build -o /dev/null .

cmd-vet:
	cd cmd && go vet ./...

cmd-test:
	cd cmd && go test -timeout 180s ./...

cmd-lint:
	cd cmd && golangci-lint run ./...

# The ./fcm server-side sending helper is its own Go module (fcm/go.mod) because
# it depends on net/http via google.golang.org/api, which the library forbids.
fcm-build:
	cd fcm && go build ./...

fcm-test:
	cd fcm && go test ./...

# The ./update auto-updater is its own Go module (update/go.mod) because it needs
# net/http/crypto/tls for the GitHub Releases transport, which the library forbids.
update-build:
	cd update && go build ./...

update-test:
	cd update && go test ./...

cross: cross-bsd
	GOOS=windows GOARCH=amd64 go build ./...
	GOOS=windows GOARCH=arm64 go build ./...
	GOOS=darwin GOARCH=amd64 go build ./...
	GOOS=darwin GOARCH=arm64 go build ./...
	GOOS=linux GOARCH=arm64 go build ./...

cross-bsd:
	CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build ./...
	CGO_ENABLED=0 GOOS=netbsd GOARCH=amd64 go build ./...

# Android tooling path (no cgo). The real JNI build needs the NDK and is driven
# by the Android build tool (`go run ./cmd build`).
cross-android:
	CGO_ENABLED=0 GOOS=android go build ./...

# Build release binaries for the full target matrix: the appkit CLI from ./cmd
# as build/appkit_<target> and the demo app from ./demo as
# build/appkit_demo_<target>.
dist:
	mkdir -p ./build && rm -f ./build/*
	# appkit CLI (./cmd; its own Go module).
	cd cmd && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_windows_amd64.exe .
	cd cmd && CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_windows_arm64.exe .
	cd cmd && CGO_ENABLED=0 GOOS=windows GOARCH=386 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_windows_386.exe .
	cd cmd && CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_darwin_amd64 .
	cd cmd && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_darwin_arm64 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_amd64 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_arm64 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=386 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_386 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_armv7 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_armv6 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=5 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_armv5 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=loong64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_loong64 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=ppc64le go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_ppc64le .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=riscv64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_riscv64 .
	cd cmd && CGO_ENABLED=0 GOOS=linux GOARCH=s390x go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_linux_s390x .
	cd cmd && CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_freebsd_amd64 .
	cd cmd && CGO_ENABLED=0 GOOS=freebsd GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_freebsd_arm64 .
	cd cmd && CGO_ENABLED=0 GOOS=netbsd GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_netbsd_amd64 .
	cd cmd && CGO_ENABLED=0 GOOS=netbsd GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ../build/appkit_netbsd_arm64 .
	# demo app (./demo).
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_windows_amd64.exe ./demo/
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_windows_arm64.exe ./demo/
	CGO_ENABLED=0 GOOS=windows GOARCH=386 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_windows_386.exe ./demo/
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_darwin_amd64 ./demo/
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_darwin_arm64 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_amd64 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_arm64 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=386 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_386 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_armv7 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_armv6 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=5 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_armv5 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=loong64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_loong64 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=ppc64le go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_ppc64le ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=riscv64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_riscv64 ./demo/
	CGO_ENABLED=0 GOOS=linux GOARCH=s390x go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_linux_s390x ./demo/
	CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_freebsd_amd64 ./demo/
	CGO_ENABLED=0 GOOS=freebsd GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_freebsd_arm64 ./demo/
	CGO_ENABLED=0 GOOS=netbsd GOARCH=amd64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_netbsd_amd64 ./demo/
	CGO_ENABLED=0 GOOS=netbsd GOARCH=arm64 go build -trimpath -ldflags="-s -w -buildid=" -o ./build/appkit_demo_netbsd_arm64 ./demo/

js-check:
	@command -v node >/dev/null 2>&1 || { echo "js-check: node is required (the injected JS is parsed and behavior-tested with it)"; exit 1; }
	go test -run 'Script|Bridge' -count=1 .

check-imports:
	@for dir in . cmd; do \
		forbidden="$$(cd $$dir && go list -f '{{range .Imports}}{{println .}}{{end}}{{range .TestImports}}{{println .}}{{end}}{{range .XTestImports}}{{println .}}{{end}}' ./... | sort -u | grep -E '^(net/http|crypto/tls)$$')"; \
		if [ -n "$$forbidden" ]; then \
			echo "check-imports ($$dir): forbidden stdlib imports found:"; \
			echo "$$forbidden"; \
			exit 1; \
		fi; \
	done; \
	echo "check-imports: ok (no net/http or crypto/tls imports)"

fmt:
	gofmt -w .

tidy:
	go mod tidy

demo:
	mkdir -p ./build && go build -trimpath -o ./build/demo ./demo/

# Build the showcase demo as a release APK (demo/appkit.yml; needs the Android
# toolchain from `appkit doctor --fix`).
demo-apk:
	cd cmd && go run . --config ../demo/appkit.yml build

# Build the release APK plus every desktop package format configured in
# demo/appkit.yml (Linux deb/rpm/apk/ipk/arch, Windows MSI, macOS universal).
demo-pack:
	cd cmd && go run . --config ../demo/appkit.yml pack --format all

clean:
	rm -rf ./build
	rm -rf ./demo/bin
	rm -rf ./coverage.out
