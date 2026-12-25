# 토문 인사 승인

상태와 요청의 허용 쌍만 제안 근거가 된다. 관리자·승인·지문·세대·허용본·의존성·관리권 중 하나라도 확인되지 않으면 거절한다.

## tangdown:주제

- 이 문서는 `policy` 의 `Approval` 이다

## tangdown:참조

- `비교` 는 `tangstd/expression` 에서 참조한다

## tangdown:규칙

- `전이` 는 {value: 맥락["change"]["transition"], list: "absent/install,active/update,active/stop,active/retire,stopped/resume,stopped/retire,failed/stop,failed/retire,pending/stop,pending/retire,unbound/stop,unbound/retire,unbound/update"} 를 기준으로 하는 `비교`.`IsIn` 쓰는 규칙이다
- `admin 미확인` 은 {value: 맥락["change"]["admin"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `confirmed 미확인` 은 {value: 맥락["change"]["confirmed"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `reviewed 미확인` 은 {value: 맥락["change"]["reviewed"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `current 미확인` 은 {value: 맥락["change"]["current"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `allowed 미확인` 은 {value: 맥락["change"]["allowed"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `dependencies 미확인` 은 {value: 맥락["change"]["dependencies"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `ownership 미확인` 은 {value: 맥락["change"]["ownership"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다

## tangdown:사안

- `상태 변경` 의 경우에
  1. `전이` 는 일반 규칙이다
- `승인` 의 경우에
  1. `가능` 은 `상태 변경` 판정 쓰는 일반 규칙이다
  2. `admin 미확인` 은 예외 규칙이다
  3. `confirmed 미확인` 은 예외 규칙이다
  4. `reviewed 미확인` 은 예외 규칙이다
  5. `current 미확인` 은 예외 규칙이다
  6. `allowed 미확인` 은 예외 규칙이다
  7. `dependencies 미확인` 은 예외 규칙이다
  8. `ownership 미확인` 은 예외 규칙이다
  9. `admin 미확인` 이면 `가능` 무효다
  10. `confirmed 미확인` 이면 `가능` 무효다
  11. `reviewed 미확인` 이면 `가능` 무효다
  12. `current 미확인` 이면 `가능` 무효다
  13. `allowed 미확인` 이면 `가능` 무효다
  14. `dependencies 미확인` 이면 `가능` 무효다
  15. `ownership 미확인` 이면 `가능` 무효다
