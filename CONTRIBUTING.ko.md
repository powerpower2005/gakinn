# gakinn 기여 안내

[English](CONTRIBUTING.md)

한국어와 영어 기여를 모두 환영합니다. Git과 Go 1.25 이상을 준비하고 작업용 브랜치를 만들어 주세요. 새로운 문구는 [한국어 번역 목록](internal/i18n/ko.go)에 등록하세요. 형식 인수가 있는 오류는 `i18n.Errorf`로 만들고 두 언어에서 명령을 시험하세요. JSON 필드와 식별자, 사용자 입력은 번역하지 않습니다.

## 변경하기 전에

버그 제보에는 `gakinn --version`, 운영체제, 최소 설정과 재현 명령을 포함해 주세요. 기능 제안에는 현재 작업 흐름과 원하는 결과를 적어 주세요. 변경할 명령의 [CLI 계약](docs/CLI명세.md)과 [저장소 규격](docs/저장소규격.md)을 먼저 읽어 주세요. 테스트에는 임시 디렉터리와 독립된 Git 원격을 사용합니다. 실제 자격 증명·실행 매핑·사내 결과물 주소를 커밋하지 마세요.

## 기본 검사

저장소 루트에서 실행합니다. `gofmt -l`이 출력하는 파일 중 수정한 파일에만 `gofmt -w`를 적용해 주세요.

```sh
gofmt -l cmd internal crds integration tools
go mod verify
go vet ./...
go test ./...
```

## 통합과 부하 검사

별도 Git 저장소, CI 또는 저장 형식을 변경했다면 관련 시험을 추가로 실행합니다. Git을 병렬로 실행하는 부하 시험은 격리된 환경에서만 사용하세요.

```sh
GAKINN_E2E=1 go test -count=1 -v ./integration
GAKINN_STRESS=1 GAKINN_ISOLATED=1 go test -count=1 -v ./integration -run TestTwentyProcesses
GAKINN_SCALE=1 go test -count=1 -v ./internal/storage -run TestOrderIndexScale
```

PowerShell에서는 예를 들어 `$env:GAKINN_E2E = "1"`을 지정한 다음 같은 Go 명령을 실행합니다. 선택형 Kubernetes 변경에는 [Helm 검사와 격리 클러스터 시험](.github/workflows/ci.yml)을 포함합니다. `integration/kind.sh`는 새 Docker 컨테이너와 클러스터를 만드는 일회성 CI 환경 전용입니다.

전체 파일을 생성하는 대규모 시험과 레이스 검사 명령은 [테스트와 패키징](docs/testing.ko.md)을 참고하세요.

## Pull request

PR에는 사용자에게 보이는 변화, 테스트 결과, 이전 기록과 재시도에 미치는 영향을 적어 주세요. 형식 변경에는 기존 기록을 읽는 회귀 테스트를 추가합니다. 보안 문제는 [비공개 제보 안내](SECURITY.md)를 따라 주세요. 프로젝트는 [Apache-2.0](LICENSE)을 적용합니다. 기여할 권리가 있는 코드만 제출해 주세요. 새 의존성을 추가할 때는 [제3자 고지](THIRD_PARTY_NOTICES)도 갱신합니다.
