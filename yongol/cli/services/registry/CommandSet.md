# TRMan이 제공하는 조회 명령 목록

## tangdown:주제

- 이 문서는 `registry` 의 `CommandSet` 이다

## tangdown:참조

- `인사` 는 `consumer/pkg/registry` 에서 참조한다
- `response` 는 `tangstd/response` 에서 참조한다

## tangdown:업무

- `CommandSet` 을 한다면
  1. {request: 맥락["request"]} 로 `인사`.`CommandSet` 해서 {service: 맥락["result"]["service"], commands: 맥락["result"]["commands"]} 에 쓴다
  2. {service: 맥락["result"]["service"], commands: 맥락["result"]["commands"]} 로 `response`.`JSON` 한다
