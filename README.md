# TRMan

TRMan은 통문에서 인증한 관리자가 검토하고 승인한 토문의 설치, 판 변경, 정지, 재개, 퇴역을 관리한다. FrontMan의 MAN 탭에서 관리한다. 배포 기본값은 복제본 0개와 빈 허용 목록이다.

## 신뢰 경계

- 통문은 사용자 인증과 서비스별 접근을 맡는다. TRMan에는 통문의 요청만 닿아야 한다. 통문의 관리자 전용 서비스 이름은 `trman`이다. 내부 HTTP는 8080을 쓴다. [운영 준비](k8s/README.md)를 마치기 전에는 개방하지 않는다.
- TRMan은 통문이 넣은 단일 `X-Tongmun-Email`을 쉼표로 구분한 `TRMAN_ADMINS`와 대조한다. 변경 요청에는 외부 HTTPS Host와 정확히 일치하는 Origin도 필요하다. 통문은 외부의 위임 헤더를 제거하고 인증한 이름을 넣어야 한다.
- [OpenAPI](yongol/cli/api/openapi.yaml)와 [승인 정책](yongol/cli/services/policy/Approval.md)이 계약이다. GateMan에는 이 두 경로를 실제 계약에 맞춰 등록한다. TRMan에는 별도 웹 화면이나 WebSocket, 업무 CLI가 없다.
- 승인 이력은 MsgMan과 같은 PostgreSQL의 [전용 스키마](k8s/trman.sql)에 쓴다. 관리자 식별자와 당시 승인 내역은 접근을 제한한 업무 기록이다. 자동 삭제하지 않는다. 운영자가 승인 보존 기한과 열람자를 관리한다. 통문이나 MsgMan의 원장을 직접 쓰지 않는다. MsgMan 쪽 [최소 권한 함수](../msgman/k8s/trman.sql)가 허용한 이름·주제·만료만 반영한다.

## 카탈로그와 승인

`TRMAN_CATALOG`는 읽기 전용 JSON 파일 경로다. 아래는 형식을 설명하는 합성 값이다. 운영자는 각 릴리스의 AsyncAPI와 이미지, 대상별 자원·권한 상한을 확인한 뒤 버전을 불변으로 발행한다.

```json
{"items":[{"name":"demo","title":"예제","description":"합성 예제","versions":[{
  "version":"1.0.0","image":"registry.example/demo",
  "digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "resources":["cpu=250m","memory=256Mi","storage=0"],
  "dependencies":[],"permissions":[],"publish":["demo.done"],"subscribe":["demo.ask"]
}]}]}
```

`permissions`는 사람이 검토할 설명 목록이다. 임의 RBAC를 생성하지 않는다. 실제 권한은 운영자가 허용한 대상의 실행 환경 및 MsgMan 발행·구독 범위로 제한한다. 추가 권한이 필요한 토문은 사전 검증이 필요하다. 의존성은 토문 이름으로 적는다. 여러 판을 합친 의존 그래프에 순환이 있으면 목록을 거절한다. 누락되거나 준비되지 않은 의존 토문은 자동 설치하지 않는다.

1. `GET /api/trman/catalog`에서 현재 판, 승인할 판의 지문, 권한, 의존성, 실행 상태를 확인한다. 조회는 배포·등록을 수행하지 않는다. 기존 승인판이 목록에서 제거돼도 그 기록으로 정지·퇴역할 수 있다.
2. `POST /api/trman/change`에 `name`, `version`, `action`, `revision`, `approval`, `confirmed: true`를 보낸다. `approval`은 관리자·목록·대상·판·이력 세대의 대조값이다. 사람의 동의와 인증은 별도로 확인한다. 이미지나 배포 명세는 요청에서 받지 않는다.
3. 변경은 PostgreSQL 세션 잠금으로 한 번에 한 건씩 처리한다. 검토본이 바뀌었거나 이미 처리된 요청, 동시 변경은 409로 거절한다. 승인 후 단계별 실행에 앞서 기록을 커밋한다. 저장이 실패하면 후속 단계를 수행하지 않는다.
4. `install`은 새 관리 대상만 다룬다. `update`는 기존 승인 회수와 실행 중지를 확인한 뒤 다른 판으로 교체한다. 해당 토문에 의존하는 실행 중인 토문이 있으면 정지·퇴역·업데이트를 보류한다. 무중단 갱신을 보장하지 않는다.
5. `stop`과 `retire`는 메시지 권한부터 회수한다. 퇴역은 종결이며 이름을 재사용하지 않는다. 인증서·업무 자료·PVC·백업을 삭제하지 않는다. `resume`은 검토한 판 그대로 실행을 다시 맞춘다. 첫 설치가 중단돼 실행 자원이 없으면 같은 승인판으로 생성한다.
6. `running`은 장부의 실행 의도다. API는 파드와 인증서, 해당 세대의 MsgMan 접속·등록이 모두 확인될 때만 `active`와 `ready: true`를 반환한다. 첫 접속 실패나 연결 단절 뒤에는 개별 토문이 재접속해야 한다. MsgMan 중단 시 새 권한을 주지 않는다.
7. 상태가 `pending`이면 관리자가 단계와 관측 결과를 다시 확인한다. `failed` 또는 중단된 변경은 원인 해소 후 정지와 재개를 각각 다시 승인한다. 중단된 퇴역은 퇴역을 다시 승인해 같은 권한 회수 세대를 대조한다. 승인 없이 자동 재시도하거나 이전 판으로 되돌리지 않는다. 관리 표식이 다른 자원은 인수하지 않는다.

## 검증

용골 v11 개발판으로 `yongl check yongol`을 수행한다. 생성은 매번 저장소 밖의 새 폴더를 골라 `yongl gen yongol <새 폴더>`로 진행한다. 생성된 `backend/`에서 `go test -race ./...`, `go vet ./...`, `go build -o <출력 경로> ./cmd`로 검사한다. 빌드 시 디렉터리 이름과 겹치지 않도록 출력 경로를 `-o`로 지정한다.

검증 범위는 합성 카탈로그, 상태 전이와 실패, 격리 PostgreSQL의 승인 경합, 모의 Kubernetes API, 별도 MsgMan 합성 시험이다. 운영 인증·실제 클러스터·실제 설치와 전체 종단 연결은 검증하지 않았다.
