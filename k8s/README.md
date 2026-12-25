# TRMan 설치 경계

로컬 설치에서 `tongctl`은 서명된 묶음을 확인한 후 카탈로그 ConfigMap의 빈 `installed.json`에 초기 설치 계획을 기록한다. `items` 배열에는 auditman, frontman, gateman, msgman, roleman, tongmun, trman의 `name`과 `version`만 각각 한 번씩 담는다. TRMan은 완전한 명부만 현황판에 표시하며, 이를 실행 상태나 인가의 근거로 사용하지 않는다. 개별 토문의 설치 후보는 기존 `catalog.json`으로 별도 관리한다.

기본 명세는 실행되지 않는다. 복제본은 0이고 카탈로그는 비어 있으며 API 서버 송신과 설치 대상 허용 목록이 닫혀 있다. 운영자가 준비할 항목은 다음과 같다.

1. 통문의 관리자 인증과 위임 경로에서 외부 요청의 신원 헤더를 제거하고 검증된 단일 `X-Tongmun-Email`을 설정한다. NetworkPolicy를 실제로 집행하는 CNI와 통문 전용 파드 레이블을 확인한다. HTTP 8080은 ClusterIP 전용이다. 노드나 임의 파드가 관리자 헤더를 직접 보낼 수 있는 환경은 별도의 신뢰 경계가 확보될 때까지 사용하지 않는다.
2. MsgMan과 같은 DB에 전용 역할과 `trman.sql` 및 MsgMan 쪽 등록 권한을 준비한다. `trman-db` Secret의 `pgpass`와 `trman-admins` Secret의 `emails`(쉼표 구분)를 운영자가 제공한다. PostgreSQL 접속 경로와 TLS 검증, 대상 환경의 API 서버 주소·포트에 한정한 송신 정책을 별도로 검토한다. 클러스터 관리자 자격을 주지 않는다.
3. 불변 ConfigMap의 `catalog.json`을 승인본으로 교체한다. Kustomize의 이름 해시와 연결된 볼륨 참조를 유지한다. TRMan 자체 이미지도 검증한 digest로 교체한다. 웹 승인 정보, 명시한 버전, 태그 없는 저장소 경로, sha256 digest, CPU·메모리·저장공간이 맞아야 새 판을 적용한다.
4. `admission.yaml`은 운영자 전용 선행 자원으로 기본 Kustomization과 분리했다. 설치 대상 이름은 `targets`, 각 이름과 이미지의 조합은 `images`에 CEL 문자열 목록으로 넣는다. 기본값은 유효한 대상을 허용하지 않는다. 정책과 Binding은 TRMan 전용 SA의 변경에만 작동한다. cert-manager CRD와 대상 Kubernetes 버전에서 정책 형식·타입 검사와 허용/거절 동작을 먼저 확인한다. RBAC의 create는 resourceNames로 제한할 수 없어 이 단계 없이 대상 RoleBinding을 적용하지 않는다.
5. 각 승인 대상에 대해 `target/`의 Namespace 이름을 승인한 신규 전용 이름으로 교체하고 Kustomize로 렌더링한다. Role의 resourceNames, 대상 네임스페이스와 RoleBinding 주체 `trman/trman`을 대조한다. 다른 작업을 공유하거나 제삼자가 쓰는 네임스페이스를 사용하지 않는다. 파드 목록 권한은 종료 중인 파드까지 확인하는 데 사용하며 요청은 메타데이터 한 건으로 제한한다. 해당 권한 자체는 대상 네임스페이스의 파드 목록 전체를 허용한다. TRMan은 Secret, Issuer, RBAC, Namespace를 직접 읽거나 작성하지 않는다.
6. 대상 네임스페이스에 동명 Issuer와 MsgMan 서버 CA ConfigMap `<이름>-msgman-ca`의 `ca.crt`를 준비한다. Issuer는 MsgMan이 신뢰하는 전용 CA를 사용한다. 대상이 CA 개인키에 접근할 수 없어야 한다. MsgMan의 서버 인증서 DNS 이름은 `msgman.msgman.svc`를 포함해야 한다. MsgMan 수신 정책에도 승인한 대상만 허용한다. 대상 파드는 `wss://msgman.msgman.svc:8443/ws`로 직접 연결한다.
7. 저장공간이 0 또는 생략이면 자료 볼륨을 연결하지 않는다. 양수일 때만 동명 Bound PVC가 필요하며 요청량이 일치해야 한다. PVC는 `app.kubernetes.io/name=<이름>`, `app.kubernetes.io/managed-by=trman` 표시를 운영자가 붙여 제공한다. 자동 인수·생성·확장·삭제하지 않는다. 자료는 `/data`, 임시 캐시는 `/tmp`에 둔다. UID/GID 65532와 읽기 전용 루트, 무인자 기본 실행 및 인증서 교체 후 재접속을 대상 이미지가 지원해야 한다.

## 권한과 일회 작업 준비

- 현재 소스의 실행 명령은 `trman serve`다. 무인자는 도움말을 표시한다. 기존 서버 이미지를 새 명세와 혼용하지 않는다.
- RoleMan의 `roleman.roleman.svc:8443` 서버 CA는 ConfigMap `trman-roleman-ca`의 `ca.crt`, TRMan 클라이언트는 Secret `trman-roleman-tls`의 `tls.crt`, `tls.key`다. CN과 DNS SAN은 모두 `trman`이다. `TRMAN_ROLEMAN_CA_FILE`, `TRMAN_ROLEMAN_CERT_FILE`, `TRMAN_ROLEMAN_KEY_FILE`로 지정한다. 운영자가 RoleMan에서 토문 주체와 발행·구독·임무별 직접 권한을 먼저 승인한다.
- MsgMan의 `msgman.msgman.svc:8443` 서버 CA는 ConfigMap `trman-msgman-ca`, 클라이언트는 Secret `trman-client-tls`에 같은 키 이름을 쓴다. 단일 URI는 `spiffe://tongmun.com/ns/trman/sa/trman`이다. MsgMan에서 `trman`은 별도 초기 신원으로 발행 없이 `task.requested`만 구독하도록 승인한다. 발행자도 지정 명령 권한이 있어야 한다. SDK는 `TONGMUN_CLIENT_URL` 및 `TONGMUN_CLIENT_{CA,CERT,KEY}_FILE`을 쓴다. 양쪽 수신 정책도 별도로 확인한다. 인증서 누락 시 해당 경로는 닫히고 관리자의 기존 권한 회수 경로는 유지한다.
- 작업 생성 정책 `trman-task.tongmun.com`의 `approved`는 `이름=이미지@sha256:지문|CPU|메모리` 목록이다. 자원은 API 서버가 정규화한 문자열을 쓴다. 승인 전 기본 목록은 닫혀 있다. 대상 Role은 TRMan에만 파드 생성과 고정 이름 `<이름>-task`의 조회·삭제를 허용한다. 작업 파드는 토큰·인증서·볼륨·별도 인자 없이 한 번 실행한다. 정지 시 소유 표시와 UID를 대조한다. 종료한 작업 파드는 다음 작업 또는 정지 시 회수한다. 실제 클러스터에서 정책 컴파일과 기본값 주입 후 동작은 별도 검증해야 한다.

## 실행과 회수

서버 설치 어댑터는 대상별 동명 ServiceAccount, Certificate, Deployment만 만든다. 인증서 URI는 `spiffe://tongmun.com/ns/<이름>/sa/<이름>` 하나이고 용도는 ClientAuth다. 개인키 교체를 cert-manager에 위임하며 Secret `<이름>-client-tls`는 대상 파드만 읽는다. 자동 마운트 토큰과 대상용 Kubernetes 권한은 부여하지 않는다.

변경 시 장부가 먼저 MsgMan 권한을 회수한다. 어댑터는 복제본 0과 컨트롤러 반영 및 기존 파드 소멸을 최대 60초 확인한다. 이름과 관리 표시가 일치하지 않으면 변경하지 않는다. 업데이트는 resourceVersion을 대조한 뒤 템플릿을 교체한다. 설치·기동 요청 성공만으로 서비스가 준비되지는 않는다. 인증서 상태·만료와 현재 판의 파드 준비는 어댑터가, 등록과 실연결은 별도 장부에서 확인한다.

정지와 퇴역은 기존 판이 카탈로그에서 제외돼도 가능하다. 자료·계정·인증서 객체를 삭제하지 않으므로 cert-manager 갱신은 계속될 수 있다. 메시지 사용 권한은 MsgMan 장부에서 회수하며 인증서 자체의 폐기나 CA 철회와 별개다. 보존 대상 정리와 영구 폐기는 별도 승인 사항이다.

### 배포 전 연결 대조

대상 파드가 `wss://msgman.msgman.svc:8443/ws`로 직접 나갈 수 있는지와 [MsgMan 수신 정책](../../msgman/k8s/msgman.yaml)이 해당 네임스페이스를 허용하는지를 함께 확인한다. 카탈로그 등록으로 MsgMan의 NetworkPolicy가 자동 변경되지는 않는다. 대상이 서버를 검증할 CA와 MsgMan이 클라이언트를 검증할 CA는 용도가 다르다.

인증서 Secret의 파일 교체, 대상 클라이언트의 새 파일 로드, MsgMan 재등록을 차례로 구별한다. TCP 준비 검사와 인증서 발급 성공만으로 업무 연결을 확인할 수 없다. 운영 적용 전에는 교체 뒤 새 접속 세대와 승인한 주제 전체가 일치하는지, 이전 권한이 회수됐는지 확인한다.

## 비공개 초기 설치판

[init.json](init.json)은 이번 권한·임무 연동 이전의 고정판이다. 최신 이미지, SQL, 인증서 및 네트워크 설정을 포함하는 새 묶음은 만들지 않았다. 기존 파일은 초기 설치에 동의한 뒤 사용하는 오프라인 목록이다. 일반 Kustomize 기본값은 그대로 둔다. 설치판은 Linux amd64용 OCI 이미지 다이제스트를 고정하고 복제본 하나를 실행한다. 이미지 참조의 `registry.invalid`는 외부 배포처가 아니므로 같은 다이제스트의 이미지를 사용 가능한 내부 경로에 준비해야 한다.

MsgMan의 `sql-bootstrap` Job이 먼저 완료되어야 한다. 이 Job이 [등록 이력 표](trman.sql)와 등록 함수 권한을 같은 트랜잭션으로 준비한다. `trman` 실행 계정에는 메시지 원장 접근 권한이 없다. `/health`는 HTTP 응답 여부만 확인한다. 통문 인증을 거친 카탈로그 조회와 승인된 대상의 실제 WSS 등록은 별도로 검증한다. 초기 카탈로그는 비어 있으며 API 서버 송신 허용과 대상별 RBAC는 자동 부여하지 않는다.

## 웹 경로의 운영 선행 조건

1. 전용 네임스페이스에 동명의 ClusterIP Service를 운영자가 준비한다. 메타데이터 라벨과 선택자는 `app.kubernetes.io/name=<대상>`, `app.kubernetes.io/managed-by=trman` 두 개다. TCP port와 숫자 targetPort는 승인한 web.port와 같아야 한다. 외부 IP와 준비 전 노출은 금지한다. 설치기에는 이름으로 제한한 Service 조회만 허용한다. 기본 NetworkPolicy는 수신을 차단한다. 별도 승인으로 통문 프록시에서 해당 포트로 들어오는 경로만 연다.
2. `trman.sql` 적용 후 `trman.web_desired`에는 최신 실행 세대의 유효한 등록 요청만 남는다. 각 소비자는 이름·세대·token·버전·이미지 지문·web·경로·서비스와 만료를 대조한다. token은 관측을 묶는 UUID이며 인증 수단으로 쓰지 않는다. 원하는 행이 사라지거나 만료되면 해당 동적 경로를 거둔다. 장애 중에도 만료를 연장하지 않는다.
3. GateMan·RoleMan은 실제 방어·인가 정책이 승인 지문에 맞는지 확인한다. 통문은 뷰의 `gate_ready`와 `role_ready`를 확인하고 허용한 경로만 반영한다. FrontMan은 두 값과 `route_ready`가 참인 경로를 목록에 반영하고 사용자별 권한을 따로 적용한다. TRMan은 네 관측을 모두 확인한다. 승인 완료 전에는 아이콘을 열지 않는다.
4. 운영 연결은 별도 승인 사항이다. 각 소비자가 사용하는 전용 DB 역할은 각각 `trman_web_gateman`, `trman_web_roleman`, `trman_web_tongmun`, `trman_web_frontman`이다. 최소 권한은 스키마 USAGE, 위 뷰 SELECT, `web_receipts`의 자기 행 SELECT·INSERT(name,token,confirmed)·UPDATE(token,confirmed)다. 이 배포본은 소비자에게 직접 DB 접근권을 부여하지 않는다. 관측자는 실측 후 55초보다 짧게 다음과 같이 주기적으로 회신한다. 어댑터가 없는 경우에는 준비 완료로 간주하지 않는다.

```sql
INSERT INTO trman.web_receipts(name,token,confirmed) VALUES ($1,$2,$3)
ON CONFLICT(name,observer) DO UPDATE SET token=excluded.token,confirmed=excluded.confirmed;
```

CertMan에 한해 사전 승인한 ConfigMap `certman-config`의 config.json을 /run/certman/에, Secret `certman-origin-tls` 전체를 /run/origin-tls/에, Secret `certman-origin-ssh`의 id_ed25519를 /run/origin-ssh/에 읽기 전용으로 마운트한다. 추가 저장소는 허용하지 않는다. 운영자가 대상과 이미지 지문을 승인하기 전에는 설치하지 않는다. 외부 통신도 별도 승인한 대상·포트만 허용한다.
