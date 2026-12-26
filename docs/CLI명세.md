# gakinn CLI 명세

[English](cli.md)

[프로젝트 개요](overview.ko.md) · [코드 구조](architecture.ko.md) · [저장소 규격](저장소규격.md)

[사용 가이드](사용가이드.md)에서 다룬 CLI의 명령과 동작을 설명한다. 표에서는 실행 파일 이름 `gakinn`을 생략한다. 대괄호는 생략 가능한 인자이고 `<값>`은 실제 입력으로 교체한다.

## 언어와 자동화

전역 옵션 `--lang`이 `GAKINN_LANG`보다 우선하고, 둘 다 생략하면 운영체제 설정과 관계없이 영어를 사용한다. 영어는 `en`, `en-US`, `en-GB`, 한국어는 `ko`, `ko-KR`, `kr`을 지원한다. 대소문자와 지역 구분자 `-`, `_`는 구별하지 않는다. 지원하지 않는 코드는 CLI에서 오류로 처리한다.

도움말, 미리 보기, 경고, 표와 오류 설명을 선택한 언어로 표시한다. JSON 오류의 `message`는 번역하고 `code`는 고정한다. 자동화에서는 종료 코드와 JSON 필드를 사용한다. 운영체제와 외부 도구의 원본 메시지는 해당 도구의 언어로 남을 수 있다.

## 설정과 이름

`gakinn [--lang en|ko] [--config <파일>] [--debug] <명령>` 순서로 호출한다. 설정은 `--config`로 지정한 파일을 우선하고, 생략하면 현재 Git 저장소 루트의 `.gakinn.yaml`을 찾는다. Git 밖에서는 현재 디렉터리의 같은 파일을 찾는다. 명시한 파일이 없으면 실패한다. 설정 속 상대 경로는 설정 파일의 디렉터리, 명령행 경로는 현재 디렉터리 기준이다.

| 입력 | 검증 기준 |
|---|---|
| [프로젝트 설정](../schemas/gakinn.schema.json) | 소스, 형식, Counter, Store, 최신 정책과 제품별 정책 |
| [제품 구성](../schemas/product.schema.json) | 제품명과 버전, 선택적 수동 번호, 구성 요소와 결과물 선택 |
| 프로젝트·제품·구성 요소 이름 | 영문 대소문자와 숫자로 시작하고 이후 영문·숫자·점·밑줄·하이픈을 허용한다. 1~128자, 대소문자 구별 |
| 브랜치·버전 | 원문을 보존한다. 빈 값과 제어 문자는 거부한다. 원래 브랜치의 `/`와 버전의 `+`를 경로 구분자로 쓰지 않는다 |
| 파일 경로·인코딩 | UTF-8 설정과 JSON을 사용한다. 이름을 파일 경로로 직접 쓰지 않는다. `.`, `..`와 경로 구분자는 프로젝트 이름으로 허용하지 않는다 |

저장소 이름이 위 규칙에 맞지 않으면 `project`를 별도로 지정한다. 리비전은 양의 정수다. YAML 버전 값과 실행 ID는 문자열로 읽어야 하므로 숫자처럼 보이는 버전은 따옴표로 감싼다. 중복 키, 중복 구성 요소 이름 및 같은 구성 요소의 중복 결과물 쌍은 거부한다. 정수는 부호 없는 64비트 범위에서 손실 없이 읽고 최댓값에서 증가를 거부한다. Git 재시도 시간은 양의 정수 뒤에 `ms`, `s`, `m`, `h` 중 하나를 쓴다.

### 최소 설정 예시

```yaml
project: client
base: "0.3.2"
format: "{{.Base}}-{{.Branch}}.{{.Revision}}.{{.Commit}}"
counter:
  type: local
  path: .gakinn/counter
  scope: project
store:
  type: file
  path: .gakinn/store
latest:
  strategy: revision
```

단일 머신 예시다. `local`의 기본 경로는 `.gakinn/counter`, `file`의 기본 경로는 `.gakinn/store`다. 두 전용 디렉터리를 분리하고 저장소에 커밋하지 않는다. 공유 Git 구성은 [공유 설정 예시](../examples/shared.yaml)를 따른다. 복구 기준을 공유하는 팀은 `recovery.path`에 모든 작성자가 접근할 독립 디렉터리를 지정한다. 미지정 시 외부 기준 확인은 꺼진다.

## 빌드와 제품 명령

### 초기화와 빌드

| 명령 | 입력·효과 | 성공 시 표준 출력 |
|---|---|---|
| `store init [--target <대상>]` | 기본 `all`은 설정된 Git 대상이다. `counter` 또는 `store`로 개별 선택한다 | 대상별 초기화 결과와 ID |
| `store info --target <대상> [--json]` | `counter` 또는 `store`를 읽는다. 새 저장소를 만들지 않는다 | 해당 ID와 `storageVersion` |
| `bump <단위> [--from <기준>] [--write]` | `major`, `minor`, `patch` 중 하나. 쓰려면 `--from` 필수 | 계산한 기준 버전 한 줄 |
| `generate` | 번호와 대상을 확정하고 작업 파일을 쓴다 | 전체 버전 한 줄 |
| `append --name <이름> --type <종류> --platform <대상> --uri <주소>` | 작업 파일에 결과물 추가 또는 교체 | 없음 |
| `append --from <파일> [--from <파일> …]` | 같은 빌드의 복사본을 모두 검증한 뒤 병합한다. 개별 결과물 옵션과 함께 쓰지 않는다 | 없음 |
| `publish [--target-store-id <ID>]` | 작업 파일 발행. 대상이 `null`인 파일에는 ID 필수 | 발행한 빌드 버전 한 줄 |

다음은 Git Store의 `store info` 출력 예시다. 파일 Store와 로컬 Counter는 최초 데이터 변경 후 `storageVersion`이 2다. 실제 ID는 설치별로 다르다.

```json
{"storeId":"store-a83f21","storageVersion":1}
```

Store 없이 생성한 빌드를 나중에 발행할 때는 등록한 ID와 `store info` 결과가 같은지 확인한다. 다음 두 명령 사이에 운영자가 기대한 대상인지 확인하는 단계가 있다.

```sh
gakinn --config cd/gakinn.yaml store info --target store --json
gakinn --config cd/gakinn.yaml publish --target-store-id store-a83f21
```

### 제품 구성과 발행

| 명령 | 입력·효과 | 성공 시 표준 출력 |
|---|---|---|
| `product compose -f <구성> -o <잠금 파일>` | 정책과 발행본을 확인한 다음 제품 번호와 결과물을 고정한다 | 잠금 파일의 SHA-256 소문자 16진수 64자리 한 줄 |
| `product publish -f <잠금 파일> --expected-sha256 <체크섬>` | 테스트 잡의 체크섬, Store ID, 번호 방식과 발급처를 재검사한다 | 발행한 제품 버전 한 줄 |

테스트 잡이 넘긴 값을 사용한다. 새 번호가 필요한 재구성과 동일 파일의 발행 재시도는 [제품 번호 규칙](사용가이드.md#실습용-git-원격에서-두-저장소-연결하기)을 따른다.

### 발행본 조회

| 빌드 | 제품 | 출력 |
|---|---|---|
| `get [--project <이름>] <버전>` | `product get --product <이름> <버전>` | 공개 JSON 객체 |
| `latest [--project <이름>] --branch <원본명>` | `product latest --product <이름>` | 전체 버전 한 줄 또는 `--json`의 버전 객체 |
| `list [--project <이름>] [--branch <원본명>]` | `product list --product <이름>` | 최근 발행 순서의 표 또는 `--json` 배열 |

빌드 프로젝트는 인자, 설정, 현재 저장소명 순서로 선택한다. 두 목록의 `--limit`은 양의 정수로 기본 20이다. `--before <버전>`은 같은 필터에 속한 해당 버전 직전부터 읽는다. 빈 배열은 성공이다. 조회 결과에 내부 실행 ID와 발행 조건을 노출하지 않는다.

## 추가 명령

| 명령 | 범위 |
|---|---|
| `projects`, `products` | `--after <이름>`, `--limit <수>`, `--json`으로 이름 탐색 |
| `product diff --product <이름> <이전> <이후> [--json]` | 차이가 있어도 비교 완료는 성공 |
| `append … --file <경로>` | 개별 결과물의 SHA-256·크기 추가 |
| `init`, `doctor` | 설정 작성과 읽기 전용 진단. `store init`과 별개 |
| `inspect [--field <경로>]`, `inspect --json` | 작업 파일 요약·단일 값·전체 JSON 중 하나 |
| `generate`, `publish`, `product compose`, `product publish`의 `--dry-run` | 필수 입력과 조건을 읽기 전용으로 확인. 예상 번호는 미확정이다 |
| `bump auto`, `bump … --tag` | 선택형 증가 정책과 태그 생성 |
| `render`, `plugin check`, `export --target <대상> --version <버전>` | 템플릿 출력, 시험용 계약 검사, 내보내기. `export`에는 `--project`와 `--product` 중 하나를 지정한다 |

**주의** · `plugin check`는 외부 저장소와 Counter에 시험 데이터를 쓰며, `create` 모드 Exporter는 클러스터에 리소스를 등록할 수 있다. [시험용 대상](플러그인.md#계약-검사)에서만 실행한다.

### 결과물 검사

```sh
gakinn verify --project client --version 0.3.2-main.313.38cdcab --mode access
gakinn product verify --product payment --version 1.2.0 --mode integrity --json
```

두 명령은 `--mode` 생략 시 `auto`다. `--json`은 [검사 보고서](CLI명세.md#결과물-검사)를 반환한다. 각 항목의 `status`는 접근과 검사 결과, `verification`은 검사 방식, `integrity`는 실제로 확인한 무결성을 나타낸다.

| 사례 | status | verification | integrity | 그 항목만 있을 때 종료 코드 |
|---|---|---|---|---|
| `access`로 파일을 읽을 수 있음 | `available` | `access` | `not_checked` | 0 |
| `auto`로 검사한 파일에 체크섬이 없음 | `available` | `access` | `not_checked` | 0 |
| `integrity`에 필요한 파일 검증 정보가 없음 | `unsupported` | `checksum` | `not_checked` | 2 |
| 파일 체크섬 또는 크기 불일치 | `mismatch` | `checksum` | `failed` | 2 |
| OCI 매니페스트 일치 | `available` | `manifest` | `verified` | 0 |
| OCI 매니페스트 조회 권한 부족 | `access_denied` | `manifest` | `not_checked` | 2 |

`access`는 전체 파일을 내려받지 않는다. 제한된 읽기로도 판정할 수 없으면 미확인 사유를 보고한다. `integrity`가 필요한 배포 잡에서는 `access`의 성공을 무결성 검증으로 사용하지 않는다.

## 종료 코드와 오류

| CLI 코드 | 의미 | 자동화에서의 처리 |
|---|---|---|
| 0 | 요청 완료, 동일 내용 재시도 또는 빈 조회 목록 | 정상 출력 사용 |
| 1 | 명령 실행 실패, 잘못된 입력, 충돌, 조회 실패, 결과 미확인 | 표준 오류의 원인을 확인한다. 미확정 쓰기는 상태 조회가 먼저다 |
| 2 | 결과물 검사를 완료했지만 전부 통과하지 못했거나 대상이 비어 있음 | 표준 출력의 검사 보고서를 보존하고 배포를 보류한다 |

JSON 결과를 내는 명령의 코드 1은 표준 출력을 비우고 표준 오류에 `code`, `message`를 담은 JSON 한 건을 쓴다. `--debug`를 켜도 이 스트림에 다른 로그를 섞지 않는다. 일반 모드에서는 사람이 읽을 설명을 표준 오류로 보낸다.

| 오류 코드 | 의미 |
|---|---|
| `INVALID_INPUT` / `NOT_FOUND` | 인자·설정·작업 파일 오류 / 조회 대상 없음 |
| `STORE_UNAVAILABLE` / `ACCESS_DENIED` | 저장소 연결 실패 / 명령 실행 권한 부족 |
| `STORE_MISMATCH` / `COUNTER_MISMATCH` | 다른 발행 대상 / 다른 발급처 또는 단위 |
| `CONFLICT` / `UNSUPPORTED_FORMAT` | 정책·번호·내용 충돌 / 지원하지 않는 형식 |
| `OUTCOME_UNKNOWN` / `RECOVERY_REQUIRED` | 쓰기 결과 미확인 / 복구 완료 전 쓰기 차단 |

외부 실행 파일의 [프로토콜 종료 코드](플러그인.md#외부-실행-파일-규약)는 CLI 내부에서 해석한다. 플러그인의 3·4를 CLI 종료 코드로 그대로 전달하지 않는다.
