# Arcus 클러스터 운영 가이드

이 문서는 arcusctl을 사용해 Arcus Community Edition 또는 Arcus Enterprise Edition 클러스터를 배포하고 운영 중에 캐시 노드를 추가·제거하거나 버전을 변경하는 방법을 설명합니다.

배포에 필요한 환경과 운영 장비의 상태 저장 방식은 [arcusctl 시작하기](0-getting-started.md)를 먼저 참고하세요.

## 운영 흐름

Arcus 클러스터는 다음 순서로 배포하고 관리합니다.

```text
ZooKeeper 준비 -> 토폴로지 작성 -> deploy -> start -> status / list -> (필요 시 upgrade / scale-out / scale-in) -> stop -> delete
```

> [!IMPORTANT]
> 클러스터 토폴로지에는 실행 중인 ZooKeeper 앙상블 주소가 필요합니다.
>
> `deploy`와 `start`는 분리되어 있습니다. 배포가 성공해도 캐시 노드는 자동으로 시작되지 않습니다.

## 명령 요약

| 명령                                                                  | 주요 동작                                                |
| --------------------------------------------------------------------- | -------------------------------------------------------- |
| `arcusctl cluster deploy <version> <topology.yaml>`                   | 캐시 서버 바이너리 설치와 ZooKeeper 등록 정보 생성       |
| `arcusctl cluster start <servicecode> [options]`                      | 클러스터 내 캐시 노드 시작                               |
| `arcusctl cluster status <servicecode>`                               | 캐시 노드별 실행 버전과 클러스터 편입 상태 출력          |
| `arcusctl cluster list`                                               | 클러스터별 편입 노드 수와 그룹 수 출력                   |
| `arcusctl cluster upgrade <servicecode> --version <version> <target>` | 캐시 노드 또는 그룹별 버전 변경                          |
| `arcusctl cluster scale-out <servicecode> <scale-out.yaml>`           | 캐시 노드 또는 그룹 추가                                 |
| `arcusctl cluster scale-in <servicecode> <target> [--purge]`          | 캐시 노드 또는 그룹 제거                                 |
| `arcusctl cluster stop <servicecode> [options]`                       | 클러스터 내 캐시 노드 중지                               |
| `arcusctl cluster delete <servicecode> [--purge]`                     | 클러스터 등록 정보 삭제 및 선택적으로 설치 디렉터리 삭제 |
| `arcusctl cluster sync-zk <servicecode>[,...]`                        | ZooKeeper 앙상블 구성에 맞춰 저장된 접속 주소 갱신       |

## 토폴로지 작성

Edition에 맞는 토폴로지 예시를 복사한 뒤 환경에 맞게 수정할 수 있습니다.

- [Community 토폴로지 예시](../examples/cluster-community-topology.yaml)
- [Enterprise 토폴로지 예시](../examples/cluster-enterprise-topology.yaml)

### Community 예시

```yaml
servicecode: my-cluster
path: /home/arcus/apps/arcus-memcached
zookeeper: 192.0.2.11:2181,192.0.2.12:2181,192.0.2.13:2181

servers:
  - address: 192.0.2.21:11211

  - address: 192.0.2.22:11211

  - address: 192.0.2.23:11211
    config:
      options: "-m 128 -v"

globalConfig:
  options: "-t 4 -c 1024 -b 1024 -B auto -m 64"
```

### Enterprise 예시

```yaml
servicecode: my-repl-cluster
path: /home/arcus/apps/arcus-memcached
zookeeper: 192.0.2.11:2181,192.0.2.12:2181,192.0.2.13:2181

servers:
  - address: 192.0.2.21:11211
    group:
      name: g1
      role: master
      port: 33533

  - address: 192.0.2.22:11211
    group:
      name: g1
      role: slave
      port: 33533

  - address: 192.0.2.23:11211
    group:
      name: g2
      role: master
      port: 33533

  - address: 192.0.2.24:11211
    group:
      name: g2
      role: slave
      port: 33533

globalConfig:
  options: "-t 8 -m 128"
```

### 기본 필드

| 필드                       | 설명                                                       | 필수   |
| -------------------------- | ---------------------------------------------------------- | ------ |
| `servicecode`              | 클러스터를 식별하는 고유 이름                              | 예     |
| `path`                     | 캐시 서버를 설치할 원격 장비의 기준 경로                   | 예     |
| `zookeeper`                | 쉼표로 구분한 ZooKeeper 앙상블 주소                        | 예     |
| `servers`                  | 하나 이상의 캐시 노드 목록                                 | 예     |
| `servers[].address`        | `<host>:<port>` 형식의 고유한 캐시 노드 주소(포트 1~65535) | 예     |
| `servers[].config.options` | 특정 캐시 노드에 추가할 실행 옵션                          | 아니요 |
| `globalConfig.options`     | 모든 캐시 노드에 공통으로 적용할 실행 옵션                 | 아니요 |
| `servers[].group`          | Enterprise 캐시 노드의 replication group 설정              | 조건부 |

하나의 토폴로지에 Community Edition 캐시 노드와 Enterprise Edition 캐시 노드를 함께 정의할 수 없습니다.

> [!WARNING]
> `-p`, `-P`, `-z`, `-d` 옵션은 arcusctl이 직접 구성합니다. 토폴로지의 `options`에는 해당 옵션을 지정하지 마세요.

### Group 필드

Enterprise Edition에서는 모든 캐시 노드에 `group`을 지정해야 합니다.

| 필드   | 설명                      |
| ------ | ------------------------- |
| `name` | Replication group 이름    |
| `role` | `master` 또는 `slave`     |
| `port` | Replication에 사용할 포트 |

Enterprise 토폴로지에는 다음 규칙이 적용됩니다.

- 각 group에는 `master`가 정확히 하나 있어야 합니다.
- 각 group에는 `slave`를 하나만 지정하거나 생략할 수 있습니다.
- Replication 포트는 `1`부터 `65535` 사이여야 합니다.

## `cluster deploy`

새 Arcus 클러스터를 배포합니다.

### 명령 형식

```sh
arcusctl cluster deploy <version> <topology.yaml>
```

### 실행 예시

배포를 시작하기 전에 배포 대상과 설치 경로를 출력하고 진행 여부를 확인합니다.

#### Community

```sh
arcusctl cluster deploy 1.16.1 cluster-community-topology.yaml
```

```text
Arcus cluster "my-cluster" will be deployed (edition: community, version: 1.16.1)

ADDRESS             DIRECTORY

192.0.2.21:11211    /home/arcus/apps/arcus-memcached/1.16.1
192.0.2.22:11211    /home/arcus/apps/arcus-memcached/1.16.1
192.0.2.23:11211    /home/arcus/apps/arcus-memcached/1.16.1

Attention:
  1. If the topology is not what you expected, check your yaml file.
  2. Please confirm there is no port/directory conflicts in same host.
Proceed with deployment? (y/N):
```

#### Enterprise

```sh
arcusctl cluster deploy 0.12.1-E cluster-enterprise-topology.yaml
```

Enterprise 클러스터는 배포 대상의 replication group, role도 함께 출력합니다.

```text
Arcus cluster "my-repl-cluster" will be deployed (edition: enterprise, version: 0.12.1-E)

GROUP  ROLE    ADDRESS             DIRECTORY

g1     master  192.0.2.21:11211    /home/arcus/apps/arcus-memcached/0.12.1-E
g1     slave   192.0.2.22:11211    /home/arcus/apps/arcus-memcached/0.12.1-E
g2     master  192.0.2.23:11211    /home/arcus/apps/arcus-memcached/0.12.1-E
g2     slave   192.0.2.24:11211    /home/arcus/apps/arcus-memcached/0.12.1-E

Attention:
  1. If the topology is not what you expected, check your yaml file.
  2. Please confirm there is no port/directory conflicts in same host.
Proceed with deployment? (y/N):
```

토폴로지가 유효하고 서비스 코드가 중복되지 않으면 배포 계획을 표시합니다.
승인하면 캐시 서버를 설치하고 ZooKeeper에 클러스터와 캐시 노드를 등록합니다.

### 아카이브 준비

Community 아카이브는 다음 위치에 내려받거나 기존 파일을 재사용합니다.

```text
<home>/images/arcus-community/arcus-memcached-<version>.tar.gz
```

Enterprise 아카이브는 자동으로 내려받지 않습니다. 배포 전에 다음 위치에 직접 준비해야 합니다.

```text
<home>/images/arcus-enterprise/arcus-memcached-<version>.tar.gz
```

### 운영 장비의 배포 정보

배포 정보는 다음 위치에 저장됩니다.

```text
<home>/clusters/arcus/<servicecode>/
├── meta.yaml
└── topology.yaml
```

`meta.yaml`에는 서비스 코드, 캐시 노드별 버전(`node_versions`)과 최초 배포 시간을 기록합니다.
배포 직후에는 모든 캐시 노드의 버전이 같습니다. 다음은 첫 번째 캐시 노드만 `1.16.2`로 업그레이드한 예시입니다.

```yaml
servicecode: my-cluster
node_versions:
  192.0.2.21:11211: 1.16.2
  192.0.2.22:11211: 1.16.1
  192.0.2.23:11211: 1.16.1
deployed_at: 2026-08-01T12:30:02+09:00
```

`topology.yaml`에는 캐시 노드 목록, 그룹 구성 및 실행 옵션을 저장합니다.
`upgrade`는 `meta.yaml`의 캐시 노드별 버전을 갱신합니다. `scale-out`과 `scale-in`은 캐시 노드 구성과 버전 목록을 함께 갱신합니다.

### 원격 장비의 설치 경로

캐시 서버는 원격 장비의 다음 경로에 버전별로 설치됩니다.

```text
<path>/<version>/
├── bin/memcached
├── lib/
├── src/
└── arcus-memcached-<version>.tar.gz
```

같은 호스트에서는 버전별로 한 번만 빌드하며, 해당 버전이 이미 설치되어 있으면 재사용합니다.

### ZooKeeper 등록

Edition에 따라 다음 ZNode를 생성합니다.

Community Edition은 `/arcus`를 root로 사용합니다.

```text
/arcus/cache_list/<servicecode>
/arcus/client_list/<servicecode>
/arcus/cache_server_mapping/<host>:<port>/<servicecode>
```

Enterprise Edition은 `/arcus_repl`을 root로 사용합니다.

```text
/arcus_repl/cache_list/<servicecode>
/arcus_repl/client_list/<servicecode>
/arcus_repl/cache_server_mapping/<host>:<port>/<servicecode>^<group-name>^<host>:<replication-port>
/arcus_repl/group_list/<servicecode>/<group-name>
```

### 배포 실패 시 확인

> [!WARNING]
> 배포 중 오류가 발생해도 완료된 작업은 자동으로 롤백되지 않습니다.

오류 메시지에 표시된 원격 장비에서 다음 경로가 생성되었는지 확인하세요.

```text
<path>/<version>
```

ZooKeeper에 클러스터 등록 정보가 일부 생성되었는지 확인하고, 운영 장비의 다음 경로도 함께 확인하세요.

```text
<home>/clusters/arcus/<servicecode>
```

`<path>/<version>`은 같은 원격 장비의 다른 클러스터가 공유할 수 있으므로 삭제하기 전에 사용 여부를 확인하세요.

## `cluster start`

각 캐시 노드를 `meta.yaml`에 기록된 버전으로 시작합니다.

### 명령 형식

```sh
arcusctl cluster start <servicecode> [options]
```

전체를 시작하려면 옵션을 생략하세요. Community는 `--node`로 캐시 노드 하나를, Enterprise는 `--group`으로 그룹 하나를 지정할 수 있습니다.

### 실행 예시

#### Community

```sh
arcusctl cluster start my-cluster
arcusctl cluster start my-cluster --node 192.0.2.22:11211
```

#### Enterprise

```sh
arcusctl cluster start my-repl-cluster
arcusctl cluster start my-repl-cluster --group g1
```

Enterprise는 `master`를 먼저 시작한 뒤 `slave`를 시작합니다.

일부만 시작되었다면 `cluster status`로 상태를 확인한 뒤 실패한 대상만 다시 시작하세요.

## `cluster status`

Arcus 클러스터의 상태를 확인합니다.

### 명령 형식

```sh
arcusctl cluster status <servicecode>
```

### 실행 예시

#### Community

```sh
arcusctl cluster status my-cluster
```

캐시 노드별 실행 버전과 클러스터 편입 여부를 표시합니다.

```text
Arcus cluster "my-cluster" (edition: community)
Nodes: 3/3 healthy

ADDRESS           VERSION  ZK
192.0.2.21:11211  1.16.2   joined
192.0.2.22:11211  1.16.1   joined
192.0.2.23:11211  1.16.1   joined
```

#### Enterprise

```sh
arcusctl cluster status my-repl-cluster
```

Enterprise 클러스터는 `cache_list`에서 확인한 실제 그룹과 역할도 출력합니다.

```text
Arcus cluster "my-repl-cluster" (edition: enterprise)
Nodes: 4/4 healthy

GROUP  ROLE    ADDRESS           VERSION   ZK
g1     master  192.0.2.21:11211  0.12.2-E  joined
g1     slave   192.0.2.22:11211  0.12.2-E  joined
g2     master  192.0.2.23:11211  0.12.1-E  joined
g2     slave   192.0.2.24:11211  0.12.1-E  joined
```

`Nodes`는 정상 캐시 노드 수와 토폴로지의 전체 캐시 노드 수를 보여 줍니다. 클러스터에 편입되고 정상 응답하는 캐시 노드만 정상으로 집계합니다.

| 항목            | 의미                                                             |
| --------------- | ---------------------------------------------------------------- |
| `VERSION`       | 실제 실행 버전. 응답을 확인할 수 없으면 `-`                      |
| `ZK`            | 편입 시 `joined`, 미편입 시 `not joined`, 조회 실패 시 `unknown` |
| `GROUP`, `ROLE` | 현재 그룹과 역할. 미편입 시 `-`, 조회 실패 시 `unknown`          |

편입 여부를 조회할 수 없으면 정상 캐시 노드 수도 `unknown`으로 표시됩니다.
`Warnings`에서 응답 실패나 토폴로지와의 차이를 확인하세요. 다음은 캐시 노드가 응답하지만 클러스터에 편입되지 않은 경우입니다.

```text
Warnings:
  192.0.2.23:11211:
    - not joined in cache_list
```

## `cluster list`

운영 장비에서 관리하는 클러스터별로 캐시 노드와 그룹의 편입 현황을 표시합니다.

### 명령 및 실행 예시

```sh
arcusctl cluster list
```

```text
SERVICECODE      EDITION     NODES  GROUPS  DEPLOYED_AT
my-cluster       community   3/3    -       2026-08-01 12:30:02
my-repl-cluster  enterprise  4/4    2/2     2026-09-01 01:00:13
```

`NODES`와 `GROUPS`는 각각 편입된 수와 토폴로지에 정의된 전체 수를 표시합니다. Community에는 그룹이 없어 `-`로 표시합니다.
서비스 코드가 미등록 상태면 편입 수는 `0`, 조회에 실패하면 `unknown`입니다.

`list`는 개별 캐시 노드의 응답을 확인하지 않습니다. 전체가 편입되어 있어도 응답하지 않는 노드가 있을 수 있으므로 [cluster status](#cluster-status)로 확인하세요.

## `cluster stop`

클러스터 전체 또는 지정한 캐시 노드나 그룹을 중지합니다.

### 명령 형식

```sh
arcusctl cluster stop <servicecode> [options]
```

전체를 중지하려면 옵션을 생략하세요. Community는 `--node`로 캐시 노드 하나를, Enterprise는 `--group`으로 그룹 하나를 지정할 수 있습니다.

### 실행 예시

#### Community

```sh
arcusctl cluster stop my-cluster
arcusctl cluster stop my-cluster --node 192.0.2.22:11211
```

#### Enterprise

```sh
arcusctl cluster stop my-repl-cluster
arcusctl cluster stop my-repl-cluster --group g1
```

Enterprise는 `slave`를 먼저 중지한 뒤 `master`를 중지합니다.

일부만 중지되었다면 `cluster status`로 상태를 확인한 뒤 실행 중인 대상만 다시 중지하세요.

## `cluster upgrade`

캐시 노드 또는 그룹을 목표 버전으로 순차 재시작하고 클러스터 편입을 확인합니다.
기존 버전으로 재시작하려면 `stop`과 `start`를 사용하세요.

### 명령 형식

```sh
arcusctl cluster upgrade <servicecode> --version <version> <target>
```

```text
<target>: --node <host>:<port>[,...] | --group <group-name>[,...] | --all
```

- `--version`은 필수입니다. 같은 에디션에서 상위 또는 하위 버전을 지정할 수 있습니다. Enterprise 버전에는 `-E`를 붙입니다.
- `--node`, `--group`, `--all` 중 하나만 지정합니다. 여러 대상을 지정할 때는 쉼표로 구분하며 나열한 순서대로 처리합니다.
- `--all`은 전체를 대상으로 합니다. 이미 목표 버전인 캐시 노드는 건너뜁니다.
- 대상 중 응답하지 않는 캐시 노드가 있으면 작업을 시작하지 않습니다.

> [!CAUTION]
> 여러 대상을 지정하면 별도 대기 없이 다음 대상을 처리합니다. 특히 Community는 재시작 후 캐시 미스가 급증할 수 있습니다.
> 실서비스에서는 한 번에 캐시 노드 또는 그룹 하나씩 변경하고 부하와 캐시 미스율을 확인한 뒤 다음 작업을 진행하세요.

### 실행 예시

#### Community

```sh
arcusctl cluster upgrade my-cluster --version 1.16.2 --node 192.0.2.21:11211
arcusctl cluster upgrade my-cluster --version 1.16.2 --node 192.0.2.21:11211,192.0.2.22:11211
arcusctl cluster upgrade my-cluster --version 1.16.2 --all
```

`--node`로 지정한 캐시 노드를 하나씩 중지하고 목표 버전으로 시작합니다. 클러스터에 다시 편입되면 다음 캐시 노드를 처리합니다.

#### Enterprise

```sh
arcusctl cluster upgrade my-repl-cluster --version 0.12.2-E --group g1
arcusctl cluster upgrade my-repl-cluster --version 0.12.2-E --group g1,g2
arcusctl cluster upgrade my-repl-cluster --version 0.12.2-E --all
```

`--group`으로 지정한 그룹별로 작업합니다. 역할 전환은 arcusctl이 자동으로 수행합니다.

1. 복제 상태를 확인하고 `slave`부터 목표 버전으로 변경합니다. 동기화되지 않은 그룹은 작업을 중단합니다.
2. `master`도 변경해야 하면 동기화가 끝난 `slave`를 `master`로 전환한 뒤 기존 `master`를 재시작합니다.
3. 동기화가 완료되면 토폴로지에 지정된 역할로 복원합니다.

> [!WARNING]
> `slave`가 없는 그룹은 `master`를 직접 재시작하므로 해당 그룹의 캐시 데이터가 유실됩니다.

### Plan 출력

`CURRENT`와 `TARGET`은 현재 버전과 목표 버전입니다. `ACTION`은 상위 버전으로 변경(`upgrade`), 하위 버전으로 변경(`downgrade`), 유지(`skip`) 중 하나입니다.

#### Community

```sh
arcusctl cluster upgrade my-cluster --version 1.16.2 --all
```

```text
Checking the running version of 3 cache node(s)...
Arcus cluster "my-cluster" will be changed to 1.16.2.

ADDRESS           CURRENT  TARGET  ACTION
192.0.2.21:11211  1.16.2   1.16.2  skip
192.0.2.22:11211  1.16.1   1.16.2  upgrade
192.0.2.23:11211  1.16.1   1.16.2  upgrade

Attention:
  - Cache nodes are changed one after another with no wait between them. Wait and check the cluster yourself before changing more.

Proceed with upgrade? (y/N):
```

#### Enterprise

```sh
arcusctl cluster upgrade my-repl-cluster --version 0.12.2-E --all
```

계획의 `GROUP`과 `ROLE`은 저장된 토폴로지 기준입니다. 실제 역할이 반대인 그룹에는 역할 복원 안내가 표시됩니다.

```text
Checking the running version of 4 cache node(s)...
Arcus cluster "my-repl-cluster" will be changed to 0.12.2-E.

GROUP  ROLE    ADDRESS           CURRENT   TARGET    ACTION
g1     master  192.0.2.21:11211  0.12.2-E  0.12.2-E  skip
g1     slave   192.0.2.22:11211  0.12.2-E  0.12.2-E  skip
g2     master  192.0.2.23:11211  0.12.1-E  0.12.2-E  upgrade
g2     slave   192.0.2.24:11211  0.12.1-E  0.12.2-E  upgrade

Attention:
  - Replication groups are changed one after another with no wait between them. Wait and check the cluster yourself before changing more.

Proceed with upgrade? (y/N):
```

### 버전 변경 시 유의사항

- Enterprise는 [목표 버전의 아카이브](#아카이브-준비)를 미리 준비하세요.
- 모든 대상 호스트에 설치가 끝난 후에만 재시작합니다. 설치에 실패하면 실행 중인 캐시 노드는 그대로 유지됩니다.
- 이전 버전은 삭제하지 않습니다. 되돌리려면 `--version`에 이전 버전을 지정하세요.

### 업그레이드 실패 시 확인

> [!WARNING]
> 업그레이드 중 오류가 발생해도 완료된 작업은 자동으로 롤백되지 않습니다.

`cluster status`로 실행 버전과 역할을 확인하세요. 오류를 해결하고 중지된 캐시 노드를 시작한 뒤 같은 명령을 다시 실행합니다.
이미 목표 버전인 캐시 노드는 재시작하지 않으며, 역할이 바뀐 그룹은 동기화 후 원래 역할로 복원합니다.

## `cluster scale-out`

운영 중인 Arcus 클러스터에 특정 캐시 노드를 추가합니다.

### 명령 형식

```sh
arcusctl cluster scale-out <servicecode> <scale-out.yaml>
```

기존 캐시 노드의 버전이 서로 다르면 `cluster upgrade`로 버전을 맞춘 뒤 추가하세요.
작업 전에 `cluster status`로 실행 버전을 확인하고 추가할 주소를 다른 서비스에서 사용하지 않는지 확인하세요.

### 입력 파일

[Community 입력 파일 예시](../examples/cluster-community-scale-out.yaml) 또는 [Enterprise 입력 파일 예시](../examples/cluster-enterprise-scale-out.yaml)를 복사해 사용하세요.
최상위에는 `servers`만 작성합니다. 정의되지 않은 필드는 무시되므로 필드 이름을 확인하세요.

#### Community

```yaml
servers:
  - address: 192.0.2.24:11211

  - address: 192.0.2.25:11211
    config:
      options: "-m 128 -v"
```

#### Enterprise

```yaml
servers:
  - address: 192.0.2.25:11211
    group:
      name: g3
      role: master
      port: 33533

  - address: 192.0.2.26:11211
    group:
      name: g3
      role: slave
      port: 33533
```

- 기존 클러스터의 설정과 기록된 버전을 사용합니다. 캐시 노드별 `config.options`는 공통 옵션 뒤에 추가됩니다.
- Enterprise는 [새 그룹](#group-필드) 단위로만 추가할 수 있습니다.

### 실행 예시

승인 전에 추가할 대상과 설치 경로를 확인하세요. Enterprise의 그룹과 역할은 입력 파일 기준입니다.

Community는 주소가 같으면, Enterprise는 그룹 이름과 구성원 주소가 모두 같으면 건너뜁니다.
옵션이나 역할만 바꿔서 다시 실행해도 기존 설정은 변경되지 않습니다.

#### Community

```sh
arcusctl cluster scale-out my-cluster cluster-community-scale-out.yaml
```

```text
Arcus cluster "my-cluster" will be scaled out (edition: community, cache nodes: 3 -> 5, version: 1.16.1)

ADDRESS           DIRECTORY                                ACTION
192.0.2.24:11211  /home/arcus/apps/arcus-memcached/1.16.1  add
192.0.2.25:11211  /home/arcus/apps/arcus-memcached/1.16.1  add

Attention: adding cache nodes redistributes keys and can cause cache misses. Targets are added without a wait between them.

Proceed with scale-out? (y/N):
```

#### Enterprise

```sh
arcusctl cluster scale-out my-repl-cluster cluster-enterprise-scale-out.yaml
```

```text
Arcus cluster "my-repl-cluster" will be scaled out (edition: enterprise, cache nodes: 4 -> 6, version: 0.12.1-E)

GROUP  ROLE    ADDRESS           DIRECTORY                                  ACTION
g3     master  192.0.2.25:11211  /home/arcus/apps/arcus-memcached/0.12.1-E  add
g3     slave   192.0.2.26:11211  /home/arcus/apps/arcus-memcached/0.12.1-E  add

Attention: adding cache nodes redistributes keys and can cause cache misses. Targets are added without a wait between them.

Proceed with scale-out? (y/N):
```

### 동작 순서

먼저 모든 대상 호스트에 캐시 서버를 설치한 뒤 새 캐시 노드를 추가합니다.

- **Community**는 캐시 노드를 하나씩 시작하고 클러스터 편입을 확인합니다.
- **Enterprise**는 그룹별로 `master`의 편입을 확인한 뒤 `slave`를 시작하고 동기화를 확인합니다. `slave`가 없는 그룹은 동기화 확인을 생략합니다.

각 대상의 편입이 끝나면 운영 장비의 배포 정보를 갱신합니다. ZooKeeper에 등록되는 정보는 [배포 시](#zookeeper-등록)와 같습니다.

> [!CAUTION]
> 여러 대상을 연속으로 추가하면 키가 재분배되면서 캐시 미스가 급증할 수 있습니다.
> 실서비스에서는 한 번에 캐시 노드 또는 그룹을 하나씩 추가하고 서비스 상태를 확인하세요.
> 또한, 다음 `scale-in` 또는 `scale-out` 작업까지 1분 이상의 간격을 두는 것을 권장합니다.

### 실패 시 확인

> [!WARNING]
> 추가 중 오류가 발생해도 완료된 작업은 자동으로 롤백되지 않습니다.

`cluster status`로 편입 여부를 확인하세요. 편입 후 저장에 실패했다면 `meta.yaml`과 `topology.yaml`도 확인하세요.
원인을 해결한 뒤 같은 입력 파일로 다시 실행하면 이미 저장된 대상은 건너뜁니다.

## `cluster scale-in`

운영 중인 Arcus 클러스터에서 캐시 노드를 제거합니다.

### 명령 형식

```sh
arcusctl cluster scale-in <servicecode> <target> [--purge]
```

```text
<target>: --node <host>:<port>[,...] | --group <group-name>[,...]
```

- Community는 `--node`로 주소를, Enterprise는 `--group`으로 그룹 이름을 지정합니다. 여러 대상은 쉼표로 구분하세요.
- 토폴로지에 없는 대상은 건너뜁니다. 클러스터 전체를 제거하려면 `cluster delete`를 사용하세요.
- `--purge`를 지정하면 더 이상 사용하지 않는 설치 디렉터리도 삭제합니다.

> [!WARNING]
> `--purge`를 사용하기 전에 관련 클러스터의 배포 정보와 `node_versions`를 확인하세요.
> 정보를 읽을 수 없거나 버전이 누락되면 공유 디렉터리나 설치 기준 경로 전체가 삭제될 수 있습니다.

### 실행 예시

Enterprise의 `GROUP`은 저장된 그룹 이름이며 `ROLE`은 현재 역할입니다. 클러스터에 편입되지 않은 캐시 노드는 역할을 `-`로 표시합니다.

| SSH 접근 | `cache_list` 편입 여부 | 동작                                                         |
| -------- | ---------------------- | ------------------------------------------------------------ |
| 가능     | 편입 또는 미편입       | 실행 중인 캐시 노드를 중지하고 제거                          |
| 불가     | 편입                   | 작업 중단. SSH 연결 복구 후 재실행                           |
| 불가     | 미편입                 | `remove (unreachable)`로 표시하고 원격 중지와 파일 정리 생략 |

접근할 수 없는 호스트에서는 `--purge`를 지정해도 파일이 남습니다. 호스트 복구 후 해당 캐시 노드를 직접 중지하고 파일을 정리하세요.

#### Community

```sh
arcusctl cluster scale-in my-cluster --node 192.0.2.23:11211
arcusctl cluster scale-in my-cluster --node 192.0.2.22:11211,192.0.2.23:11211 --purge
```

다음은 첫 번째 명령의 출력 예시입니다.

```text
Arcus cluster "my-cluster" will be scaled in (edition: community, cache nodes: 3 -> 2)

ADDRESS           ACTION
192.0.2.23:11211  remove

Attention: removal redistributes keys and causes cache misses.

Proceed with scale-in? (y/N):
```

#### Enterprise

```sh
arcusctl cluster scale-in my-repl-cluster --group g2
```

```text
Arcus cluster "my-repl-cluster" will be scaled in (edition: enterprise, cache nodes: 4 -> 2)

GROUP  ROLE    ADDRESS           ACTION
g2     master  192.0.2.23:11211  remove
g2     slave   192.0.2.24:11211  remove

Attention: removal redistributes keys and causes cache misses.
The masters in cache_list are stopped after the other cache nodes.

Proceed with scale-in? (y/N):
```

### 동작 순서

1. 제거할 캐시 노드를 중지합니다. Enterprise는 대상 그룹 전체에서 현재 `master`인 노드들을 마지막에 중지합니다.
2. 모든 대상이 클러스터에서 빠지면 ZooKeeper 등록 정보와 운영 장비의 배포 정보를 정리합니다. 다른 서비스의 매핑은 유지합니다.
3. `--purge`를 지정한 경우 사용하지 않는 설치 디렉터리를 삭제합니다.

> [!CAUTION]
> 여러 대상을 함께 제거하면 짧은 시간에 키가 재분배되어 캐시 미스가 급증할 수 있습니다.
> 실서비스에서는 한 번에 캐시 노드 또는 그룹 하나씩 제거하고 서비스 상태를 확인하세요.
> 또한, 다음 `scale-in` 또는 `scale-out` 작업까지 1분 이상의 간격을 두는 것을 권장합니다.

### 실패 시 확인

> [!WARNING]
> 제거 중 오류가 발생해도 완료된 작업은 자동으로 롤백되지 않습니다.

원인을 해결한 뒤 같은 명령을 다시 실행하세요. 이미 제거된 대상은 건너뜁니다.

다음 경우에는 직접 정리해야 합니다.

- 토폴로지만 갱신된 경우 오류에 표시된 주소를 `meta.yaml`의 `node_versions`에서 제거하세요.
- 설치 디렉터리 삭제만 실패한 경우 다른 클러스터가 사용하지 않는지 확인한 뒤 직접 삭제하세요.

## `cluster sync-zk`

현재 ZooKeeper 앙상블 구성에 맞춰 Arcus 클러스터에 저장된 ZooKeeper 접속 주소를 갱신합니다.

### 명령 형식

```sh
arcusctl cluster sync-zk <servicecode>[,...]
```

여러 클러스터를 지정할 때는 서비스 코드를 쉼표로 구분합니다. 빈 값이나 중복된 서비스 코드는 허용하지 않습니다.

### 실행 예시

```sh
arcusctl cluster sync-zk my-cluster
arcusctl cluster sync-zk my-cluster,my-repl-cluster
```

두 클러스터 중 `my-cluster`에만 접속 주소 두 개가 추가되는 경우 다음과 같이 표시합니다.

```text
SERVICECODE      ACTION  ADDED                             REMOVED
my-cluster       update  192.0.2.14:2181, 192.0.2.15:2181  -
my-repl-cluster  skip    -                                 -

Proceed with sync-zk? (y/N):
```

`update` 행에는 추가할 주소(`ADDED`)와 제거할 주소(`REMOVED`)만 표시합니다.
이미 접속 주소가 일치하는 클러스터는 표 아래에 `skip`으로 표시합니다.

### 동작 순서

1. 각 클러스터의 `topology.yaml`에 저장된 `zookeeper` 주소로 접속하여 클러스터 등록 여부와 현재 앙상블 구성을 확인합니다.
2. 접속 주소가 동일한 클러스터는 건너뜁니다. 주소 순서만 다른 경우도 동일하게 처리합니다.
3. 변경할 클러스터가 있으면 각 클러스터의 변경 내용을 표시하고 한 번만 확인을 받습니다.
4. 승인하면 입력한 순서대로 각 클러스터의 `topology.yaml`에서 `zookeeper` 값을 갱신합니다.

> [!NOTE]
> `cluster sync-zk`는 운영 장비에 저장된 `topology.yaml`만 갱신합니다.
> 실행 중인 캐시 노드의 ZooKeeper 접속 주소를 직접 변경하지 않으며,
> 갱신된 주소는 이후 캐시 노드를 시작할 때 사용됩니다.

### 실패 시 확인

사전 확인 중 오류가 발생하면 파일을 변경하지 않고 즉시 중단합니다.
저장된 ZooKeeper 접속 주소로 앙상블에 접속할 수 없다면
`<home>/clusters/arcus/<servicecode>/topology.yaml`의 `zookeeper` 값을
현재 앙상블의 접속 가능한 주소로 수정한 뒤 다시 실행하세요.

저장 중 오류가 발생하면 이미 갱신한 파일은 유지하고 나머지 작업을 중단합니다.
완료, 실패, 미처리 목록을 확인하고 원인을 해결한 뒤 같은 명령을 다시 실행하세요.
현재 앙상블과 접속 주소가 일치하는 클러스터는 건너뜁니다.

## `cluster delete`

Arcus 클러스터를 삭제합니다.

### 명령 형식

```sh
arcusctl cluster delete <servicecode> [--purge]
```

기본적으로 ZooKeeper 등록 정보와 운영 장비의 배포 정보를 삭제합니다.
`--purge`를 지정하면 다른 클러스터와 공유하지 않는 설치 디렉터리도 삭제합니다.

### 실행 예시

```sh
arcusctl cluster delete my-cluster
arcusctl cluster delete my-cluster --purge
```

### 삭제 범위

실행 중인 캐시 노드가 발견되면 삭제를 중단합니다.

> [!WARNING]
> SSH 연결에 실패해도 삭제 여부를 물을 수 있습니다. 모든 캐시 노드가 중지되었는지 확인한 뒤 승인하세요.
> `--purge` 사용 전에는 [설치 경로와 버전 기록](#cluster-scale-in)도 확인하세요.

기본 `delete`는 ZooKeeper에서 다음 클러스터 등록 정보를 제거합니다. `<root>`는 Community 클러스터의 `/arcus` 또는 Enterprise 클러스터의 `/arcus_repl`을 의미합니다.

```text
<root>/cache_list/<servicecode>
<root>/client_list/<servicecode>
<root>/cache_server_mapping/<host>:<port>
```

Enterprise 클러스터는 다음 정보도 제거합니다.

```text
/arcus_repl/group_list/<servicecode>/<group-name>
```

운영 장비에서는 `<home>/clusters/arcus/<servicecode>`를 삭제하고 아카이브는 보존합니다.

업그레이드 후 더 이상 사용하지 않는 이전 버전의 설치 디렉터리는 남을 수 있습니다.

> [!CAUTION]
> 삭제 작업은 자동으로 롤백되지 않습니다. 작업 중 오류가 발생하면 ZooKeeper 등록 정보나 운영 장비의 관리 정보가 일부만 삭제된 상태로 남을 수 있습니다.
>
> `--purge`를 실행하기 전에 설치 경로가 다른 클러스터나 프로그램에서 사용되지 않는지 확인하세요.
