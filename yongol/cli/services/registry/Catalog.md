# 배포 목록

## tangdown:주제

- 이 문서는 `registry` 의 `Catalog` 이다

## tangdown:참조

- `인사` 는 `consumer/pkg/registry` 에서 참조한다
- `response` 는 `tangstd/response` 에서 참조한다

## tangdown:업무

- `Catalog` 을 한다면
  1. {request: 맥락["request"]} 로 `인사`.`Catalog` 해서 {items: 맥락["result"]["items"]} 에 쓴다
  2. {items: 맥락["result"]["items"]} 로 `response`.`JSON` 한다
