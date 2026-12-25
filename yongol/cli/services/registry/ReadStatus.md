# 선택한 토문의 실행·연결 상태

## tangdown:주제

- 이 문서는 `registry` 의 `ReadStatus` 이다

## tangdown:참조

- `인사` 는 `consumer/pkg/registry` 에서 참조한다
- `response` 는 `tangstd/response` 에서 참조한다

## tangdown:업무

- `ReadStatus` 을 한다면
  1. {request: 맥락["request"]} 로 `인사`.`ReadStatus` 해서 {service: 맥락["result"]["service"], version: 맥락["result"]["version"], state: 맥락["result"]["state"], stage: 맥락["result"]["stage"], revision: 맥락["result"]["revision"], ready: 맥락["result"]["ready"]} 에 쓴다
  2. {service: 맥락["result"]["service"], version: 맥락["result"]["version"], state: 맥락["result"]["state"], stage: 맥락["result"]["stage"], revision: 맥락["result"]["revision"], ready: 맥락["result"]["ready"]} 로 `response`.`JSON` 한다
