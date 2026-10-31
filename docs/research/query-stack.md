# 조회 스택 조사

조사일: 2026-10-31 (Asia/Seoul). 목적은 Markdown 원본에서 언제든 다시 만들 수 있는 `ctm` 조회 계층의 기술 선택 검증이다. 이 노트는 구현 완료나 검색 품질 벤치마크를 뜻하지 않는다.

현재 구현 기준은 DuckDB 2.0 이상이다. 아래 1.5.6 실행 결과는 당시 환경에서 수행한 과거 조사 기록이며 지원 버전이나 현재 기능 제약을 정의하지 않는다. 사용자 지시에 따라 버전 변경만을 이유로 동일 기능을 재테스트하지 않는다.

## 확인된 사실

### DuckDB Markdown 및 YAML

- `markdown`과 `yaml`은 DuckDB community 확장이다. 현재 upstream 저장소는 각각 `teaguesterling/duckdb_markdown`, `teaguesterling/duckdb_yaml`이다.
- Markdown 확장은 파일·섹션·블록 읽기와 표준 링크 추출, `md_extract_wikilinks`를 제공한다. 조사 당시 upstream은 코드 펜스 내부의 위키링크까지 추출한다는 제한을 명시했다. 이 기록은 2.0 이상 배포본의 현재 제한을 단정하는 근거로 사용하지 않는다.
- Markdown의 `md_extract_metadata`는 줄별 키/값을 `MAP(VARCHAR, VARCHAR)`로 읽는 간단한 처리다. 중첩 YAML, 리스트, 여러 줄 scalar를 해석하는 용도로 쓰지 않는다. 실제 YAML은 `read_yaml_frontmatter` 또는 `yaml(md_extract_frontmatter(...))` 조합을 사용한다.
- YAML의 `read_yaml_frontmatter`는 filename과 원본 YAML 객체 반환을 지원한다. Frontmatter가 없거나 비어 있는 파일은 행을 반환하지 않으므로, 전체 파일 목록을 기준으로 metadata를 LEFT JOIN해야 문서를 누락하지 않는다.

출처:

- https://duckdb.org/community_extensions/extensions/markdown
- https://github.com/teaguesterling/duckdb_markdown
- https://duckdb.org/community_extensions/extensions/yaml
- https://github.com/teaguesterling/duckdb_yaml

### DuckDB FTS

- FTS는 입력 텍스트 칼럼에서 인덱스를 만들고 `match_bm25`로 조회한다.
- 공식 1.5 문서의 기본 `ignore` 정규식은 소문자 알파벳 밖의 문자를 제거한다. 기본 설정으로 한국어 토큰을 넣으면 안 된다.
- `stemmer`, `stopwords`, `ignore`, `strip_accents`, `lower`를 지정할 수 있다. 외부 분석기로 만든 토큰을 다시 훼손하지 않도록 stemming·불용어 제거·대소문자/악센트 정규화를 끄고 공백만 분리하는 설정을 명시해야 한다.
- 1.5 공식 문서의 기본값과 로컬 실행 기록은 역사적 참고 자료다. 구현은 DuckDB 2.0 이상의 인터페이스를 기준으로 하며, 이 노트의 구버전 차이를 구현 제약이나 추가 재테스트 요구로 옮기지 않는다.

출처:

- https://duckdb.org/docs/1.5/core_extensions/full_text_search
- https://github.com/duckdb/duckdb-fts

외부 전처리 토큰용 설정(아래 로컬 실행 확인):

```sql
PRAGMA create_fts_index(
    'search_documents', 'path', 'tokens',
    stemmer = 'none',
    stopwords = 'none',
    ignore = '\s+',
    strip_accents = false,
    lower = false
);
```

`tokens`에는 빈도를 보존한 공백 구분 토큰 문자열을 넣는다. 검색어도 동일한 외부 분석기를 거쳐 전달한다. 원문을 검색 테이블에 보관하는 설계와는 구분한다.

### 로컬 실행으로 확인한 내용

워크스페이스 환경의 DuckDB CLI 1.5.6 및 설치된 community 확장으로 확인했다.

- `md_extract_wikilinks`는 실제로 inline code의 `[[inline-code]]`와 fenced code의 `[[fenced-code]]`를 모두 추출했다. 같은 실험에서 일반 `md_extract_links`는 code span의 가짜 링크를 제외했다. 위키링크는 코드 구간을 제외한 뒤 처리하는 보완이 필요하다.
- Markdown의 간단 metadata 추출에서는 aliases 리스트가 문자열이 되고 중첩 정보가 평탄화되었다. `yaml_to_json(yaml(md_extract_frontmatter(...)))` 조합은 리스트와 중첩 객체를 보존했다.
- 위 FTS 설정으로 이미 전처리한 합성 문서를 인덱싱했을 때 `인증`, `node.js`, `c++`, `context_manager`, `HTTPServer`가 각각 검색되었다. 이 용어들을 함께 넣은 conjunctive 질의는 모든 용어를 가진 문서만 반환했다.
- Python 3.14 및 `kiwipiepy==0.24.0`으로 한국어 문장과 한영 혼합 기술 문장을 분석했다. `read_yaml_frontmatter`는 `read`, `_`, `yaml`, `_`, `frontmatter`로, `C++`는 `C`, `++`로 분리되었다. `BM25`는 `BM`, `25`로 분리되었고 `C#을`의 `#을`은 hashtag로 인식되었다. 원형 식별자를 별도로 보존하는 보완이 필요하다는 근거다.
- Kiwi 실행과 합성 토큰 BM25 조회는 확인했지만, 혼합 분석기를 구현해 실제 문서 검색 품질을 비교한 단계는 아니다.

### Kiwi의 혼합 입력 지원

- Kiwi는 한국어 형태소 분석기로 품사 태그, 원문 구간, 외국어·숫자 태그(`SL`, `SN`)를 제공한다. 최신 문서는 일부 외국어 토큰에서 `script` 정보도 제공한다.
- `pretokenized`, `add_re_word`로 특정 구간의 토큰화를 지정할 수 있다. 따라서 식별자와 경로를 보호하며 한국어 분석을 병행할 수 있다.
- 이 API 제공 사실이 실제 워크스페이스의 검색 품질을 보장하는 것은 아니다. 아래 혼합 분석기 구성은 조사 결과에 따른 설계 제안이다.

출처:

- https://github.com/bab2min/kiwipiepy
- https://bab2min.github.io/kiwipiepy/

## 적용 권고

1. 문서 전체를 한 언어로 분류하지 말고, 한 분석기에서 한국어 형태소와 영문·식별자를 함께 처리한다.
2. 한국어는 명사에만 제한하지 않고 동사·형용사 어근 등 검색에 필요한 내용어도 보존한다. 조사·어미 필터는 별도 명시한다.
3. 영문은 Unicode 정규화와 casefold를 기본으로 하고, 코드 식별자·경로·버전 문자열은 원형과 분해어를 함께 고려한다. 예: `read_yaml_frontmatter`, `getUserId`, `src/foo.py`, `C++`, `C#`, `GPT-4.1`. 분해어 추가에 따른 문서 길이와 단어 빈도 영향은 작은 검색 평가셋으로 확인한다.
4. 영어 stemming은 초기 기본에서 제외한다. 일반 영어의 굴절형 매칭이 실제로 부족하면 자연어 영문에만 별도 적용하고 식별자는 보호한다.
5. `search`의 문서 분석과 질의 분석은 같은 함수를 사용한다. 모델·사전·전처리 설정과 버전을 재구축 설정에 포함한다.
6. DuckDB에는 경로·제목·metadata·해석된 링크·검색 토큰 등 파생 정보만 둔다. 원문 읽기와 결과 문맥은 파일에서 얻는다. DB 삭제 후 동일 원본과 설정으로 재구축할 수 있어야 한다.
7. 링크 추출과 링크 해석을 구분한다. 코드 영역 제외, 상대경로, 별칭, 중복 이름, 미해결 링크 판정은 `ctm`의 공통 규칙으로 두며 `read`와 link/backlink 조회가 그 규칙을 공유한다.

## 구현 전 확인할 사례

- 한국어 검색어의 조사 변화, 한영 혼합 문장, snake_case/camelCase, 경로, 기호 포함 언어명·버전명.
- Frontmatter 없는 문서, 리스트·중첩·여러 줄 YAML, 잘못된 YAML.
- 코드 예제 안의 가짜 링크, 표준 reference link, 별칭·heading fragment가 있는 wikilink.
- DB를 지우고 재구축한 뒤 경로·metadata·link graph·검색 결과가 같은지 확인한다. 점수가 같을 때는 경로 정렬 등 명시적인 tie-break를 둔다.
