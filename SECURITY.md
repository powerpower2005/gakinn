# Security policy · 보안 제보

## Reporting a vulnerability

Please keep vulnerability reports out of issues, pull requests and workflow logs. If **Report a vulnerability** is available in the repository's Security tab, use it to contact the maintainer privately. Otherwise, contact the [repository owner](https://github.com/powerpower2005) through a private channel. If you do not have one, request a private contact method without describing the vulnerability.

Include the affected commit or `gakinn --version`, operating system, affected component, impact and a minimal reproduction with synthetic data. Remove credentials, private URLs, internal run IDs, kubeconfig files and real artifact records.

The project is in development. Please indicate whether the problem also occurs on `main`. There are no separately maintained release branches.

## Operational precautions

- Plugins run with the current user's privileges. Use trusted configurations and executables.
- Run `plugin check` only against isolated test targets. It can write data and create resources.
- Use stable artifact URLs without credentials. Restrict publication rights to trusted jobs.

## 비공개 제보 방법

보안 문제의 내용은 이슈, PR, CI 로그에 올리지 마세요. 저장소 Security 탭에 **Report a vulnerability**가 보이면 그 경로로 제보하세요. 해당 기능을 쓸 수 없다면 [저장소 소유자](https://github.com/powerpower2005)에게 비공개로 연락하세요. 연락 경로를 모르면 취약점 세부 정보 없이 비공개 연락 방법만 요청하세요.

영향받는 커밋이나 버전, 운영체제, 구성 요소, 영향과 가상 데이터로 재현하는 방법을 알려 주세요. 토큰, 사내 주소, 실행 ID, kubeconfig, 실제 빌드 기록은 제외하세요.

## 운영 시 주의 사항

- 플러그인은 현재 사용자 권한으로 실행됩니다. 신뢰할 수 있는 설정과 실행 파일을 사용하세요.
- `plugin check`는 테스트 데이터를 쓰거나 리소스를 생성할 수 있습니다. 운영 계정과 분리한 시험 환경에서 실행하세요.
- 기록에는 만료되는 서명 URL이나 자격 증명 대신 고정 주소를 저장하세요. 발행 권한은 신뢰한 작업에만 부여하세요.
