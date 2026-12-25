# 개별 토문의 공식판 검토

정식 상위판 또는 현재 실행 중인 같은 판의 이미지 지문이 바뀐 경우만 교체 대상이다. 별도 발행 순번은 두지 않는다.

## tangdown:주제

- 이 문서는 `policy` 의 `OfficialUpdate` 이다

## tangdown:참조

- `비교` 는 `tangstd/expression` 에서 참조한다

## tangdown:규칙

- `서명 확인` 은 {value: 맥락["release"]["verified"]} 를 기준으로 하는 `비교`.`IsTrue` 쓰는 규칙이다
- `호환 미확인` 은 {value: 맥락["release"]["compatible"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다
- `교체 대상 미확인` 은 {value: 맥락["release"]["upgrade"]} 를 기준으로 하는 `비교`.`IsNotTrue` 쓰는 규칙이다

## tangdown:사안

- `OfficialUpdate` 의 경우에
  1. `서명 확인` 은 일반 규칙이다
  2. `호환 미확인` 은 예외 규칙이다
  3. `교체 대상 미확인` 은 예외 규칙이다
  4. `호환 미확인` 이면 `서명 확인` 무효다
  5. `교체 대상 미확인` 이면 `서명 확인` 무효다
