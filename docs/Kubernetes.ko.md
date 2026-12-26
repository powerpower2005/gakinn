# Kubernetes 연동

[English](Kubernetes.md) · [CRD](../crds) · [Helm 차트](../charts/gakinn-controller)

기본 CLI는 Kubernetes 없이 동작한다. Exporter는 발행된 기록 한 건을 내보내고, 별도로 설치하는 Controller는 Git 저장소의 발행 기록을 주기적으로 동기화한다. 두 방식 모두 네임스페이스에 속한 `gakinn.io/v1alpha1`의 `BuildVersion`과 `ProductVersion`을 사용한다.

## 기록 한 건 내보내기

`go install ./cmd/gakinn-exporter-kubernetes`로 실행 파일을 설치하고 [설정 예제](../examples/shared.yaml)의 `exporters`에 대상을 지정한다. 아래 명령에는 이미 발행한 제품 버전이 필요하다.

```sh
gakinn export --target gitops --product payment --version 1.2.0 > payment.yaml
```

`render`는 클러스터 연결 없이 YAML을 출력한다. `create`는 kubectl, 명시적인 context와 namespace, 대상 CRD 및 생성 권한이 필요하다. [빌드](../crds/buildversions.yaml)와 [제품](../crds/productversions.yaml) 중 필요한 CRD를 설치한다. 직접 등록 시 실제 스키마와 서버 모의 실행 응답을 확인한다. 동일한 객체는 다시 사용할 수 있고 내용이 다르면 덮어쓰지 않는다.

## Git에서 동기화하기

Controller는 Git 저장 형식 1을 읽는다. 읽기 전용 자격 증명을 준비한다. HTTPS를 사용한다면 기존 Secret의 `netrc` 키를 `.netrc`로 마운트한다. 공개 원격에서는 `credentialsSecretRef`를 비운다. [차트 설정](../examples/controller.yaml)을 복사하고 이미지와 원격, 구독 대상을 지정한다.

```sh
docker build -f Dockerfile.controller -t gakinn-controller:dev .
helm lint charts/gakinn-controller -f examples/controller.yaml
helm template sync charts/gakinn-controller -n payments -f examples/controller.yaml
```

클러스터에서 이미지를 받을 수 있도록 준비하고 렌더링한 권한과 구독 대상을 확인한 후 설치한다. 영어가 기본이고 `--set language=ko`를 사용하면 한국어 로그를 볼 수 있다. 리소스 이름과 필드는 바뀌지 않는다.

상태 ConfigMap에 동기화 진행 상황을 기록한다. 전체 재동기화로 누락된 리소스를 복구하고 구독별 실패를 확인한다. 기본값에서는 리소스를 자동 삭제하지 않는다. 격리된 환경에서 보관 범위, 최신 및 고정 버전 보호, 소유권과 삭제 전제 조건을 확인한 후에만 `sync.cleanup.enabled`를 켠다. 재설치로 상태 ConfigMap의 UID가 바뀌면 이전 설치가 소유한 리소스의 소유권을 가져오지 않는다.
