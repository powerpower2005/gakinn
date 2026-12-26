# 테스트와 패키징

[English](testing.md) · [기여 안내](../CONTRIBUTING.ko.md) · [CI](../.github/workflows/ci.yml)

Git과 Go 1.25 이상을 준비한다. 실행 파일 통합 시험은 임시 Git 저장소를 사용한다. 레이스 검사에는 지원되는 플랫폼과 C 도구 체인이 필요하다.

```sh
go test -count=1 ./internal/i18n ./internal/cli
GAKINN_E2E=1 go test -count=1 ./...
go test -race ./...
go run ./tools/package
(cd dist && sha256sum -c SHA256SUMS)
```

패키징 도구는 기본 CLI와 두 플러그인을 Windows amd64, Linux amd64·arm64, macOS amd64·arm64로 교차 빌드한다. 배포 전 대상 환경에서 실행을 확인한다.

## 선택 검사

동시 실행은 격리된 환경에서 시험한다. 대규모 시험에는 충분한 임시 디스크 공간이 필요하다.

```sh
GAKINN_STRESS=1 GAKINN_ISOLATED=1 GAKINN_DEFAULT_TIMEOUT=1 go test -count=1 -v ./integration -run TestTwentyProcesses
GAKINN_SCALE=1 GAKINN_FULL_SCALE=1 go test -count=1 -timeout 35m ./internal/storage -run TestOrderIndexScale
```

[Kubernetes 통합 시험](../integration/kind.sh)은 임시 클러스터 두 개와 Docker 컨테이너를 만든다. 일회용 러너에서 CI의 Kubernetes 작업을 따라 구독 격리, 복구, 고정 버전과 정리를 확인한다.
