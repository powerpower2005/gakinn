# 코드 구조

[English](architecture.md) · [프로젝트 개요](overview.ko.md) · [기여 안내](../CONTRIBUTING.ko.md)

[cmd](../cmd)의 각 실행 파일은 독립적으로 빌드할 수 있다. 기본 CLI에는 상시 실행하는 서버나 Kubernetes가 필요 없다.

| 패키지 | 책임 |
|---|---|
| [cli](../internal/cli), [i18n](../internal/i18n) | 명령과 언어 선택, 표와 JSON 출력, 오류 코드 변환 |
| [config](../internal/config), [source](../internal/source), [version](../internal/version) | 설정 검증, 커밋과 실행 식별, 버전 생성 |
| [app](../internal/app) | 작업 파일 관리, 제품 구성 선택과 정책 검증, 발행 |
| [record](../internal/record) | 공개 기록, 충돌 판정, 제품 비교 |
| [storage](../internal/storage), [fsutil](../internal/fsutil) | 번호 발급, 기록 저장, 복구와 이력 검증 |
| [plugin](../internal/plugin), [verify](../internal/verify) | 외부 실행 파일 호출과 결과물 검증 |
| [kube](../internal/kube), [kubeid](../internal/kubeid), [controller](../internal/controller) | Kubernetes 객체 변환, 이름 결정과 동기화 |

작업 파일에는 내부 실행과 발행 대상 정보가 포함될 수 있다. 외부에는 `get`으로 공개 기록을 제공한다. 발행 시 잠금 파일과 원본 기록을 대조하고, 재시도에서는 동일한 입력과 실행 식별자를 확인한다. 오류는 표시하는 시점에 번역한다. 프로그램이 사용하는 필드와 오류 코드는 유지한다.
