# gakinn · 각인

[English](README.md) · [사용 가이드](docs/사용가이드.md) · [CLI 명세](docs/CLI명세.md) · [변경 내역](CHANGELOG.ko.md) · [기여하기](CONTRIBUTING.ko.md) · [Apache-2.0](LICENSE)

**빌드 버전 하나로 소스 커밋과 결과물 주소를 찾고, 여러 저장소의 빌드를 하나의 제품 버전으로 묶는 CLI입니다.**

QA가 버그를 발견한 빌드를 다시 받거나, 지난 배포에서 API와 Worker의 어떤 조합을 사용했는지 확인할 때 씁니다. 파일 업로드와 배포는 기존 파이프라인에서 진행합니다. gakinn은 그 결과를 로컬 디렉터리나 공유 Git 원격에 기록하고 JSON으로 제공합니다.

현재 버전은 **v0.1.0-dev**입니다. 기존 사용자는 첫 쓰기 전에 [저장 형식 2 이관 안내](docs/저장소규격.md#파일-store와-로컬-counter의-형식-2)를 확인하세요.

## 언어 선택

기본 언어는 영어입니다. `gakinn --lang ko --help`로 한국어 도움말을 볼 수 있습니다. 세션 전체에 적용하려면 Bash에서 `export GAKINN_LANG=ko`, PowerShell에서 `$env:GAKINN_LANG = "ko"`를 실행하세요. 한 번만 영어로 실행하려면 명령 앞에 `--lang en`을 붙이세요. 버전과 JSON 데이터, 오류 코드는 그대로 유지됩니다.

## 첫 빌드 기록하기

Git과 Go 1.25 이상이 필요합니다. 이 저장소의 루트에서 CLI를 설치하세요. Go 실행 파일 디렉터리가 `PATH`에 없다면 [직접 빌드 방법](docs/사용가이드.md#설치와-빌드)을 사용하세요.

```sh
go install ./cmd/gakinn
gakinn --version
```

아래 명령은 새 예제 저장소에서 실행합니다. `examples/local.yaml`은 실행마다 빌드 번호를 발급하고 버전에 포함합니다. Bash 또는 Git Bash에서 그대로 실행할 수 있습니다.

```sh
git init -q -b main demo
cp examples/local.yaml demo/.gakinn.yaml
cd demo
git add .gakinn.yaml
git -c user.name=Demo -c user.email=demo@example.org commit -qm "Configure gakinn"

v=$(gakinn generate)
gakinn append --name client --type archive --platform linux/amd64 \
  --uri "https://example.org/builds/$v/client.tar.gz"
gakinn publish
gakinn get "$v"
```

`generate`는 버전과 작업 파일 `version.json`을 만듭니다. `append`는 주소를 추가하고 `publish`는 기록을 확정합니다. 이 예제의 주소는 예시 값입니다. 실제 빌드에서는 업로드한 파일의 고정 주소를 넣고 `--file`로 체크섬과 크기를 함께 기록할 수 있습니다.

```text
0.3.2-main.313.38cdcab
  │     │   │     └─ Git 커밋 앞 7자리
  │     │   └─────── 빌드 번호
  │     └─────────── 브랜치
  └───────────────── 기준 버전
```

같은 내용으로 발행을 재시도해도 최초 기록은 유지됩니다. 파일이나 주소가 달라지면 새 버전으로 발행하세요. 작업 파일과 잠금 파일은 커밋에서 제외하고, 번호와 발행 이력이 든 `.gakinn/`은 통째로 백업하세요.

## 여러 저장소를 하나의 제품으로 관리하기

결제 API만 수정한 경우 기존 Worker 빌드를 그대로 사용할 수 있습니다.

| 제품 버전 | API 빌드 | Worker 빌드 |
|---|---:|---:|
| 1.2.0 | 313 | 87 |
| 1.2.1 | 316 | 87 |

`product compose`로 각 빌드의 커밋과 선택한 결과물을 잠금 파일에 고정합니다. 통합 테스트를 통과한 파일의 SHA-256을 `product publish`에 전달합니다. 이전 조합과 변경 내역은 다음 명령으로 조회합니다.

```sh
gakinn product get --product payment 1.2.0
gakinn product diff --product payment 1.2.0 1.2.1
```

[두 저장소 실습](docs/사용가이드.md#실습용-git-원격에서-두-저장소-연결하기)은 임시 Git 원격을 만들고 빌드부터 제품 조회까지 진행합니다.

## 환경별 안내

| 하려는 일 | 문서 |
|---|---|
| 로컬 환경에서 버전 생성 및 조회 | [설정 예제](examples/local.yaml) · [명령과 JSON 출력](docs/CLI명세.md) |
| 여러 CI 러너가 번호와 기록 공유 | [Git 설정 예제](examples/shared.yaml) · [GitHub Action](action.yml) · [병렬 빌드 예제](.github/workflows/parallel.yml) |
| 조직의 CI, 버전 증가 규칙, 저장소 연결 | [플러그인 규약](docs/플러그인.md) |
| GitOps YAML 출력 또는 클러스터 자동 동기화 | [선택형 Kubernetes Exporter 및 Controller](docs/Kubernetes.ko.md) |
| 백업, 이관 및 테스트 | [저장소 규격](docs/저장소규격.md) · [테스트와 패키징](docs/testing.ko.md) |

기본 CLI는 Kubernetes 없이 동작합니다. 클러스터 자동 동기화가 필요한 팀만 [Helm 차트](charts/gakinn-controller)로 Controller를 별도 설치합니다.

## 프로젝트에 참여하기

[기여 안내](CONTRIBUTING.ko.md)에서 개발 환경과 테스트 방법을 확인하세요. 프로젝트 구성은 [프로젝트 개요](docs/overview.ko.md)와 [코드 구조](docs/architecture.ko.md)에 있습니다. 민감한 문제는 [보안 제보 안내](SECURITY.md)를 따라 주세요.

[Apache License 2.0](LICENSE) · [제3자 라이선스 고지](THIRD_PARTY_NOTICES)
