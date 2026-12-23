# ZooKeeper 운영 가이드

이 문서는 arcusctl을 사용해 ZooKeeper 앙상블을 배포하고 시작, 상태 확인, 구성 변경, 중지 및 삭제하는 방법을 설명합니다.

배포에 필요한 환경과 운영 장비의 상태 저장 방식은 [arcusctl 시작하기](0-getting-started.md)를 먼저 참고하세요.

## 운영 흐름

ZooKeeper 앙상블은 다음 순서로 배포하고 관리합니다.

```text
토폴로지 작성 -> deploy -> start -> status / list -> (필요 시 scale-out / scale-in) -> stop -> delete
```

> [!IMPORTANT]
> `deploy`와 `start`는 분리되어 있습니다. 배포가 성공해도 ZooKeeper 서버는 자동으로 시작되지 않습니다.

## 명령 요약

| 명령                                                                 | 주요 동작                                                         |
| -------------------------------------------------------------------- | ----------------------------------------------------------------- |
| `arcusctl zk deploy <version> <topology.yaml>`                       | ZooKeeper 바이너리와 서버별 설정 및 데이터 배포                   |
| `arcusctl zk start <ensemble-name> [--myid <myid>]`                  | 앙상블 내 ZooKeeper 서버 시작                                     |
| `arcusctl zk status <ensemble-name>`                                 | ZooKeeper 서버별 멤버십과 응답 상태 확인                          |
| `arcusctl zk list`                                                   | 앙상블별 정상 ZooKeeper 서버 수와 배포 시간 출력                  |
| `arcusctl zk scale-out <ensemble-name> <scale-out.yaml>`             | ZooKeeper 서버 추가 및 앙상블 편입                                |
| `arcusctl zk scale-in <ensemble-name> --myid <myid>[,...] [--purge]` | ZooKeeper 서버 제거 및 선택적으로 파일 삭제                       |
| `arcusctl zk stop <ensemble-name> [--myid <myid>]`                   | 앙상블 내 ZooKeeper 서버 중지                                     |
| `arcusctl zk delete <ensemble-name> [--purge]`                       | 앙상블 설정과 데이터 삭제 및 선택적으로 버전별 설치 디렉터리 삭제 |

## 토폴로지 작성

저장소의 [ZooKeeper 토폴로지 예시](../examples/zk-topology.yaml)를 복사한 뒤 환경에 맞게 수정할 수 있습니다.

```yaml
name: my-ensemble
path: /home/arcus/apps/zookeeper

servers:
  - myid: 1
    address: 192.0.2.11:2181:2888:3888
    config:
      dataLogDir: /home/arcus/zk/txlog/my-ensemble

  - myid: 2
    address: 192.0.2.12:2181:2888:3888

  - myid: 3
    address: 192.0.2.13:2181:2888:3888

globalConfig:
  tickTime: 2000
  initLimit: 10
  syncLimit: 5
  dataDir: /home/arcus/zk/data/my-ensemble
  dataLogDir: /home/arcus/zk/datalog/my-ensemble
  properties:
    maxClientCnxns: "60"
    autopurge.snapRetainCount: "10"
    autopurge.purgeInterval: "24"
```

### 기본 필드

| 필드                | 설명                                                                  | 필수   |
| ------------------- | --------------------------------------------------------------------- | ------ |
| `name`              | 앙상블을 식별하는 고유 이름                                           | 예     |
| `path`              | ZooKeeper를 설치할 원격 장비의 기준 경로                              | 예     |
| `servers`           | 하나 이상의 ZooKeeper 서버 목록                                       | 예     |
| `servers[].myid`    | 앙상블 안에서 중복되지 않는 ZooKeeper 서버 ID                         | 예     |
| `servers[].address` | `<host>:<client-port>:<quorum-port>:<election-port>` 형식의 고유 주소 | 예     |
| `servers[].config`  | 특정 ZooKeeper 서버에 추가하거나 덮어쓸 설정                          | 아니요 |
| `globalConfig`      | 모든 ZooKeeper 서버에 공통으로 적용할 설정                            | 아니요 |

### ZooKeeper 설정

| 필드         | 설명                                                       | 기본값                        |
| ------------ | ---------------------------------------------------------- | ----------------------------- |
| `tickTime`   | ZooKeeper의 기본 `tick` 시간                               | `2000`                        |
| `initLimit`  | follower가 leader에 연결하고 동기화할 수 있는 `tick` 수    | `10`                          |
| `syncLimit`  | follower와 leader 사이의 요청 및 응답에 허용되는 `tick` 수 | `5`                           |
| `dataDir`    | 스냅샷과 `myid`를 저장할 기준 디렉터리                     | `<path>/data/<ensemble-name>` |
| `dataLogDir` | 트랜잭션 로그를 저장할 기준 디렉터리                       | 해당 서버의 `dataDir`         |
| `properties` | 추가할 `zoo.cfg` 속성                                      | 없음                          |

`servers[].config`에 지정한 값은 `globalConfig`보다 우선합니다. `properties`는 키별로 적용합니다.

각 ZooKeeper 서버는 `dataDir`과 `dataLogDir` 아래에 `zk<myid>` 디렉터리를 사용합니다.

```text
<dataDir>/zk<myid>
<dataLogDir>/zk<myid>
```

기본 설정을 사용하는 경우 실제 경로는 다음과 같습니다.

```text
<path>/data/<ensemble-name>/zk<myid>
```

> 이 문서에서 `<ensemble-name>`은 토폴로지의 `name`에 지정한 값을 의미합니다.

## `zk deploy`

새 ZooKeeper 앙상블을 배포합니다.

### 명령 형식

```sh
arcusctl zk deploy <version> <topology.yaml>
```

### 실행 예시

```sh
arcusctl zk deploy 3.5.9 zk-topology.yaml
```

배포를 시작하기 전에 배포 대상과 설치 경로를 다음과 같이 출력하고 진행 여부를 확인합니다.

```text
ZooKeeper ensemble "my-ensemble" will be deployed (version: 3.5.9)

MYID  HOST          PORTS           DIRECTORIES

1     192.0.2.11    2181/2888/3888  /home/arcus/apps/zookeeper/3.5.9
2     192.0.2.12    2181/2888/3888  /home/arcus/apps/zookeeper/3.5.9
3     192.0.2.13    2181/2888/3888  /home/arcus/apps/zookeeper/3.5.9

Attention:
  1. If the topology is not what you expected, check your yaml file.
  2. Please confirm there is no port/directory conflicts in same host.
Proceed with deployment? (y/N):
```

`deploy`는 토폴로지의 유효성과 앙상블 이름의 중복 여부를 검증합니다. 사용자가 배포를 승인하면 다음 작업을 수행합니다.

- 원격 장비에 버전별 ZooKeeper 바이너리를 설치하거나 기존 설치를 재사용합니다.
- ZooKeeper 서버별 설정과 데이터 및 로그 디렉터리를 생성합니다.
- 운영 장비에 배포 버전, 메타데이터 및 토폴로지를 저장합니다.

### 아카이브 준비

Apache ZooKeeper 아카이브는 운영 장비의 다음 위치에 내려받거나 기존 파일을 재사용합니다.

```text
<home>/images/zookeeper/apache-zookeeper-<version>-bin.tar.gz
```

### 운영 장비의 배포 정보

배포 정보는 다음 위치에 저장됩니다.

```text
<home>/clusters/zookeeper/<ensemble-name>/
├── meta.yaml
└── topology.yaml
```

`meta.yaml`에는 앙상블 이름, ZooKeeper 버전과 최초 배포 시간을 기록합니다.

```yaml
name: my-ensemble
version: 3.5.9
deployed_at: 2026-09-01T14:44:03+09:00
```

`scale-out`과 `scale-in`은 `topology.yaml`의 서버 목록을 갱신합니다. 앙상블의 버전은 유지됩니다.

### 원격 장비의 설치 경로

ZooKeeper 바이너리는 원격 장비의 `<path>/<version>`에 설치됩니다. 앙상블별 설정과 기본 데이터는 `<path>` 아래에 별도로 생성됩니다.

```text
<path>/
├── <version>/
│   ├── bin/
│   │   └── zkServer.sh
│   ├── conf/
│   ├── docs/
│   ├── lib/
│   ├── logs/
│   └── zookeeper-<version>.tar.gz
├── conf/
│   └── <ensemble-name>/
│       └── zk<myid>/
│           ├── zoo.cfg
│           └── zoo.cfg.dynamic
└── data/
    └── <ensemble-name>/
        └── zk<myid>/
            └── myid
```

`dataDir`과 `dataLogDir`을 지정했다면 [ZooKeeper 설정](#zookeeper-설정)의 경로를 사용합니다.

같은 호스트의 여러 앙상블이 `<path>/<version>`을 공유할 수 있습니다. 운영 환경에서는 호스트당 ZooKeeper 서버 한 대를 권장합니다.

### 배포 실패 시 확인

> [!WARNING]
> 배포 중 오류가 발생해도 완료된 작업은 자동으로 롤백되지 않습니다.

오류 메시지에 표시된 원격 장비에서 다음 경로가 생성되었는지 확인하세요.

```text
<path>/<version>
<path>/conf/<ensemble-name>/zk<myid>
<dataDir>/zk<myid>
<dataLogDir>/zk<myid>
```

운영 장비에 배포 정보가 일부 저장되었을 수 있으므로 다음 경로도 함께 확인하세요.

```text
<home>/clusters/zookeeper/<ensemble-name>
```

`<path>/<version>`은 다른 앙상블이 공유하여 사용할 수 있으므로 삭제하기 전에 사용 여부를 확인하세요. 데이터와 로그 경로는 보존 필요 여부를 확인한 후 정리하세요.

## `zk start`

앙상블 전체를 시작합니다. 특정 ZooKeeper 서버만 시작하려면 `--myid`를 지정하세요.

### 명령 형식

```sh
arcusctl zk start <ensemble-name> [--myid <myid>]
```

### 실행 예시

전체 앙상블을 시작합니다.

```sh
arcusctl zk start my-ensemble
```

`myid`가 `2`인 ZooKeeper 서버만 시작합니다.

```sh
arcusctl zk start my-ensemble --myid 2
```

시작에 실패하면 `zk status`로 상태를 확인하고 실행되지 않은 ZooKeeper 서버만 다시 시작하세요.

## `zk status`

ZooKeeper 앙상블의 상태를 확인합니다.

### 명령 형식

```sh
arcusctl zk status <ensemble-name>
```

### 실행 예시

```sh
arcusctl zk status my-ensemble
```

각 ZooKeeper 서버의 역할과 연결 수를 표시합니다.

```text
ZooKeeper ensemble "my-ensemble"
Servers: 3/3 healthy

MYID  ADDRESS          VERSION  MODE      CONNECTIONS
1     192.0.2.11:2181  3.5.9    follower  12
2     192.0.2.12:2181  3.5.9    leader    15
3     192.0.2.13:2181  3.5.9    follower  10
```

`Servers`는 정상 서버 수와 토폴로지에 등록된 전체 서버 수를 보여 줍니다. 앙상블에 참여하고 정상 응답하는 ZooKeeper 서버만 정상으로 집계합니다.

| 항목          | 의미                        |
| ------------- | --------------------------- |
| `MYID`        | 토폴로지에 지정한 서버 ID   |
| `ADDRESS`     | 서버 주소와 클라이언트 포트 |
| `VERSION`     | 실행 중인 ZooKeeper 버전    |
| `MODE`        | 현재 서버 역할              |
| `CONNECTIONS` | 현재 클라이언트 연결 수     |

응답이 없으면 버전, 역할, 연결 수가 `-`로 표시됩니다. 앙상블 구성을 조회할 수 없으면 정상 서버 수가 `unknown`으로 표시됩니다.

`Warnings`에서 응답 실패나 구성 차이를 확인하세요. 다음은 `myid`가 3인 ZooKeeper 서버가 토폴로지에만 남아 있는 경우입니다.

```text
Warnings:
  myid=3 (192.0.2.13:2181):
    - not in ensemble membership
```

## `zk list`

운영 장비에서 관리하는 앙상블별로 정상 서버 수와 최초 배포 시간을 표시합니다.

### 명령 및 실행 예시

```sh
arcusctl zk list
```

```text
NAME           SERVERS    DEPLOYED_AT
dev-ensemble   3/3        2026-08-14 12:30:14
prod-ensemble  4/5        2026-06-21 01:00:03
test-ensemble  unknown/3  2026-09-01 14:44:03
```

`SERVERS`의 집계 기준은 [zk status](#zk-status)와 같습니다. `unknown`이 표시되거나 정상 서버 수가 예상보다 적으면 `zk status`로 해당 앙상블을 확인하세요.

## `zk stop`

앙상블 전체를 중지합니다. 특정 ZooKeeper 서버만 중지하려면 `--myid`를 지정하세요.

### 명령 형식

```sh
arcusctl zk stop <ensemble-name> [--myid <myid>]
```

### 실행 예시

전체 앙상블을 중지합니다.

```sh
arcusctl zk stop my-ensemble
```

`myid`가 `2`인 ZooKeeper 서버만 중지합니다.

```sh
arcusctl zk stop my-ensemble --myid 2
```

중지에 실패하면 `zk status`로 상태를 확인하고 실행 중인 ZooKeeper 서버만 다시 중지하세요.

## `zk scale-out`

운영 중인 ZooKeeper 앙상블에 ZooKeeper 서버를 추가합니다.

### 명령 형식

```sh
arcusctl zk scale-out <ensemble-name> <scale-out.yaml>
```

추가하는 ZooKeeper 서버에는 앙상블과 같은 버전을 설치합니다.

### 입력 파일

[ZooKeeper scale-out 입력 파일 예시](../examples/zk-scale-out.yaml)를 복사한 뒤 추가할 서버 정보만 작성하세요.

```yaml
servers:
  - myid: 4
    address: 192.0.2.14:2181:2888:3888

  - myid: 5
    address: 192.0.2.15:2181:2888:3888
    config:
      dataLogDir: /home/arcus/zk/txlog/my-ensemble
```

- `name`, `path`, `globalConfig`는 기존 값을 사용합니다. 서버별 `config`는 [ZooKeeper 설정](#zookeeper-설정)과 같은 방식으로 적용합니다.
- `myid`와 주소는 중복될 수 없습니다. 같은 호스트에서는 포트도 겹치지 않아야 합니다.

### 실행 예시

```sh
arcusctl zk scale-out my-ensemble zk-scale-out.yaml
```

실제 앙상블 구성이 저장된 토폴로지와 일치하면 추가할 ZooKeeper 서버와 설치 경로를 표시합니다.

```text
ZooKeeper ensemble "my-ensemble" will be scaled out (version: 3.5.9)

MYID  HOST        PORTS           INSTALL PATH                      ACTION
4     192.0.2.14  2181/2888/3888  /home/arcus/apps/zookeeper/3.5.9  add
5     192.0.2.15  2181/2888/3888  /home/arcus/apps/zookeeper/3.5.9  add

Proceed with scale-out? (y/N):
```

같은 `myid`, 주소, 설정으로 이미 추가된 ZooKeeper 서버는 건너뜁니다.

### 동작 순서

1. 모든 대상 호스트에 ZooKeeper를 설치합니다. 그사이 앙상블 구성이 바뀌면 작업을 중단합니다.
2. `myid` 순으로 한 대씩 시작하고 앙상블에 추가합니다. 편입을 확인할 때마다 `topology.yaml`을 갱신합니다.
3. 작업 완료 후 안내된 [cluster sync-zk](2-cluster-guide.md#cluster-sync-zk) 명령을 실행하여 대상 클러스터의 ZooKeeper 접속 주소를 한 번에 갱신하세요.

### 실패 시 확인

> [!WARNING]
> 추가 중 오류가 발생해도 완료된 작업은 자동으로 롤백되지 않습니다.

원인을 해결한 뒤 같은 입력 파일로 다시 실행하세요. 이미 추가된 ZooKeeper 서버는 건너뜁니다.

앙상블 편입 후 `topology.yaml` 저장에 실패했다면 재실행 전에 다음 사항을 확인하세요.

1. `zk status`로 편입 여부를 확인하고 저장 오류를 해결합니다.
2. 편입된 ZooKeeper 서버가 [저장된 토폴로지](#운영-장비의-배포-정보)에 없다면 입력 파일에서 해당 항목 전체를 `config`까지 포함해 `servers` 아래에 복사합니다.

## `zk scale-in`

운영 중인 ZooKeeper 앙상블에서 ZooKeeper 서버를 제거합니다.

### 명령 형식

```sh
arcusctl zk scale-in <ensemble-name> --myid <myid>[,...] [--purge]
```

- `--myid`로 제거할 ZooKeeper 서버를 지정합니다. 여러 대를 지정할 때는 중복 없이 쉼표로 구분합니다.
- 기존 앙상블의 과반수가 남아야 하며, 남는 서버는 모두 `leader` 또는 `follower`로 동작해야 합니다. 3대 중 최대 1대, 5대 중 최대 2대를 제거할 수 있습니다.
- 기본적으로 원격 파일은 남습니다. 설정, 데이터, 로그와 미사용 설치 디렉터리도 삭제하려면 `--purge`를 지정하세요.

> [!WARNING]
> `leader`를 제거하면 새 리더를 선출하는 동안 쓰기가 지연될 수 있습니다. 가능하면 `follower`부터 제거하세요.

### 실행 예시

```sh
arcusctl zk scale-in my-ensemble --myid 5
arcusctl zk scale-in my-ensemble --myid 4,5 --purge
```

다음은 5대로 확장한 앙상블에서 첫 번째 명령을 실행한 예시입니다.

```text
ZooKeeper ensemble "my-ensemble" will be scaled in (servers: 5 -> 4)

MYID  HOST        PORTS           MODE      ACTION
5     192.0.2.15  2181/2888/3888  follower  remove


Proceed with scale-in? (y/N):
```

`MODE`는 현재 역할이며 응답이 없으면 `-`로 표시합니다.

| ACTION          | 의미                                                     |
| --------------- | -------------------------------------------------------- |
| `remove`        | 앙상블에서 제거할 ZooKeeper 서버                              |
| `cleanup`       | 이미 앙상블에서 빠져 있어 중지 및 정리만 필요한 서버     |
| `(unreachable)` | SSH로 접근할 수 없어 원격 작업을 건너뛸 서버에 붙는 표시 |

> [!WARNING]
> SSH로 접근할 수 없는 호스트의 ZooKeeper 서버가 정상 응답하면 작업을 중단합니다.
> 상태 확인에도 실패하면 프로세스가 실행 중인 채로 앙상블에서 제외될 수 있습니다. `--purge` 사용 여부와 관계없이 호스트 복구 후 직접 중지하고 파일을 정리하세요.

### 동작 순서

1. 지정한 대상을 앙상블에서 한꺼번에 제외합니다.
2. 제외를 확인한 뒤 접근 가능한 ZooKeeper 서버를 중지하고 저장된 토폴로지를 갱신합니다.
3. 작업 완료 후 안내된 [cluster sync-zk](2-cluster-guide.md#cluster-sync-zk) 명령을 실행하여 대상 클러스터의 ZooKeeper 접속 주소를 한 번에 갱신하세요.

`--purge`로 원격 장비에서 제거되는 경로는 다음과 같습니다.

```text
<path>/conf/<ensemble-name>/zk<myid>
<dataDir>/zk<myid>
<dataLogDir>/zk<myid>
<path>/<version>    # 같은 원격 장비의 다른 ZooKeeper 서버가 사용하지 않는 경우
```

### 실패 시 확인

> [!WARNING]
> 제거 중 오류가 발생해도 완료된 작업은 자동으로 롤백되지 않습니다.

`zk status`로 구성을 확인하고 원인을 해결한 뒤 같은 명령을 다시 실행하세요. 이미 제거된 대상은 건너뜁니다.

설치 디렉터리 삭제만 실패한 경우에는 재실행해도 삭제되지 않습니다. 다른 앙상블이 사용하지 않는지 확인한 뒤 직접 정리하세요.

## `zk delete`

ZooKeeper 앙상블을 삭제합니다.

### 명령 형식

```sh
arcusctl zk delete <ensemble-name> [--purge]
```

기본적으로 운영 장비의 배포 정보와 원격 장비의 설정, 데이터, 로그를 삭제합니다.
`--purge`를 지정하면 다른 앙상블이 사용하지 않는 설치 디렉터리도 삭제합니다.

### 실행 예시

```sh
arcusctl zk delete my-ensemble
arcusctl zk delete my-ensemble --purge
```

### 삭제 범위

모든 ZooKeeper 서버의 중지를 확인한 뒤 삭제 여부를 묻습니다. 실행 중인 서버가 있거나 중지 여부를 확인할 수 없으면 삭제를 중단합니다.

다음 경로가 삭제됩니다.

```text
<path>/conf/<ensemble-name>/zk<myid>
<dataDir>/zk<myid>
<dataLogDir>/zk<myid>
<path>/<version>    # --purge로 사용하지 않는 설치 디렉터리만 삭제
<home>/clusters/zookeeper/<ensemble-name>    # 운영 장비
```

운영 장비의 아카이브는 보존합니다.

> [!CAUTION]
> 삭제한 데이터는 자동으로 복구되지 않습니다. 필요한 데이터는 미리 백업하고 다른 앙상블과 공유하는 경로가 없는지 확인하세요.
