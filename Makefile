.PHONY: build web check dev test android listen

build: web
	go build -o bin/lirik ./cmd/lirik

web:
	cd web && npm ci --silent && npm run build

# lirik-listen, which records a song the Spotify app plays for listening (macOS 14.2+);
# scripts/listen-setup.sh sets up the rest.
listen:
	swiftc -O -o bin/lirik-listen tools/listen/listen.swift

check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test ./...
	cd web && npm run check

test:
	go test ./...

dev:
	go run ./cmd/lirik serve --data ./data --addr 127.0.0.1:8740 --trust 127.0.0.1/32

JAVA_HOME ?= $(HOME)/.local/opt/jdk17
ANDROID_HOME ?= $(HOME)/Android/sdk

# The Android app: builds and signs android/dist/lirik.apk (key in ~/.config/lirik/android, or -Plirik.secrets=DIR).
android:
	cd android && JAVA_HOME="$(JAVA_HOME)" ANDROID_HOME="$(ANDROID_HOME)" ./gradlew -q assembleRelease
	test -f android/app/build/outputs/apk/release/app-release.apk || { echo "unsigned: no key in ~/.config/lirik/android"; exit 1; }
	mkdir -p android/dist
	cp android/app/build/outputs/apk/release/app-release.apk android/dist/lirik.apk
