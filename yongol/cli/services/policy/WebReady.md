# 승인된 웹 등록의 관측

## tangdown:주제

- 이 문서는 `policy` 의 `WebReady` 이다

## tangdown:참조

- `비교` 는 `tangstd/expression` 에서 참조한다

## tangdown:규칙

- `방어` 는 {value: 맥락["web"]["gateman"]} 를 기준으로 하는 `비교`.`IsTrue` 쓰는 규칙이다
- `인가 미확인` 은 {value: 맥락["web"]["roleman"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `경로 미확인` 은 {value: 맥락["web"]["tongmun"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `목록 미확인` 은 {value: 맥락["web"]["frontman"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다

## tangdown:사안

- `WebReady` 의 경우에
  1. `방어` 는 일반 규칙이다
  2. `인가 미확인` 은 예외 규칙이다
  3. `경로 미확인` 은 예외 규칙이다
  4. `목록 미확인` 은 예외 규칙이다
  5. `인가 미확인` 이면 `방어` 무효다
  6. `경로 미확인` 이면 `방어` 무효다
  7. `목록 미확인` 이면 `방어` 무효다
