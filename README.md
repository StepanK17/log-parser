# Log Parser

Go-сервис для импорта диагностических логов из архива, сохранения результата в PostgreSQL и получения топологии через REST API.

## Что парсится

Основной вход сервиса - zip-архив из папки `data/`.

В текущем тестовом архиве:

```text
data/log.zip
  log/
    ibdiagnet2.db_csv
    ibdiagnet2.sharp_an_info
```

`ibdiagnet2.db_csv` содержит несколько CSV-секций:

```text
START_NODES
START_PORTS
START_SWITCHES
START_SYSTEM_GENERAL_INFORMATION
```

`ibdiagnet2.sharp_an_info` содержит дополнительные key-value параметры свитчей.

Папка `log/` содержит исходные распакованные файлы из задания и используется как reference для просмотра структуры логов. Рабочий API по требованиям ТЗ читает архивы из `data/`, поэтому для импорта используется `data/log.zip`.

## Требования

- Docker
- Docker Compose

Для локальной разработки без Docker:

- Go 1.24+
- PostgreSQL

## Быстрый запуск

```bash
make up
```

Команда выполняет `docker compose up -d --build`.

По умолчанию приложение публикуется на порту `8080`.

Если порт `8080` занят:

```bash
PORT=18080 make up
```

Проверка:

```bash
curl http://127.0.0.1:8080/health
```

или, если запускали с `PORT=18080`:

```bash
curl http://127.0.0.1:18080/health
```

Остановка:

```bash
make down
```

## Переменные окружения

| Переменная | Значение по умолчанию | Описание |
| --- | --- | --- |
| `DATABASE_URL` | `postgres://postgres:postgres@localhost:5432/log_parser?sslmode=disable` | DSN PostgreSQL |
| `PORT` | `8080` | Порт HTTP-сервера |
| `LOG_LEVEL` | `info` | Уровень логирования: `debug`, `info`, `warn`, `error` |
| `DATA_DIR` | `data` | Папка, внутри которой сервис ищет архивы |

В Docker Compose `DATA_DIR=/app/data`, а локальная папка `./data` монтируется внутрь контейнера read-only.

## Makefile

```bash
make
```

Показывает список доступных команд.

Основные команды:

```bash
make up       # собрать и запустить app + db
make down     # остановить сервисы
make logs     # смотреть логи приложения
make ps       # статус сервисов
make check    # gofmt, tests, go vet, golangci-lint
```

Для локального запуска без Docker можно использовать:

```bash
make run
```

В этом случае PostgreSQL должен быть доступен по `DATABASE_URL`.

## API

### Health

```bash
curl http://127.0.0.1:8080/health
```

Ответ:

```json
{"status":"ok"}
```

### Импорт архива

```bash
curl -X POST http://127.0.0.1:8080/api/v1/parse/ \
  -H 'Content-Type: application/json' \
  -d '{"path":"log.zip"}'
```

Ответ:

```json
{"log_id":1}
```

`path` должен быть относительным путем внутри `DATA_DIR`. Абсолютные пути и выход за пределы `DATA_DIR` отклоняются.

### Метаданные лога

```bash
curl http://127.0.0.1:8080/api/v1/log/1
```

Пример ответа:

```json
{
  "id": 1,
  "source_path": "log.zip",
  "status": "parsed",
  "nodes_count": 5,
  "ports_count": 151,
  "created_at": "2026-05-11T20:15:46Z",
  "parsed_at": "2026-05-11T20:15:46Z"
}
```

### Топология

```bash
curl http://127.0.0.1:8080/api/v1/topology/1
```

Ответ содержит:

- `nodes` - узлы из секции `NODES`;
- `ports` - порты из секции `PORTS`;
- `edges` - связи между портами.

В текущих логах нет явной секции линков или neighbor-данных, поэтому `edges` возвращается пустым массивом. `nodes` и `ports` при этом заполняются из лога:

```json
{
  "log_id": 1,
  "nodes": [
    {
      "id": 1,
      "log_id": 1,
      "node_guid": "0xhost1",
      "node_desc": "HOST_1",
      "node_type": 1,
      "num_ports": 1,
      "class_version": 1,
      "base_version": 1,
      "system_image_guid": "0xhost1",
      "port_guid": "0xhost1"
    }
  ],
  "ports": [
    {
      "id": 1,
      "node_id": 1,
      "node_guid": "0xhost1",
      "port_guid": "0xhost1",
      "port_num": 1
    }
  ],
  "edges": []
}
```

### Детали узла

```bash
curl http://127.0.0.1:8080/api/v1/node/2
```

Возвращает узел и связанную запись `nodes_info`, включая:

- паспортные данные из `SYSTEM_GENERAL_INFORMATION`;
- switch-поля из `SWITCHES`;
- sharp-параметры из `ibdiagnet2.sharp_an_info`.

### Порты узла

```bash
curl http://127.0.0.1:8080/api/v1/port/2
```

Возвращает список портов узла по внутреннему `node_id`.

## Модель данных

Минимальные таблицы из ТЗ:

```text
logs
nodes
ports
nodes_info
```

Связи:

```text
nodes.log_id -> logs.id
ports.log_id -> logs.id
ports.node_id -> nodes.id
nodes_info.log_id -> logs.id
nodes_info.node_id -> nodes.id
```

Широкие поля портов и дополнительные параметры свитчей сохраняются в `JSONB`, чтобы не раздувать схему десятками редко используемых колонок.

Миграция находится в `migrations/001_init.sql` и применяется автоматически при старте приложения.

## Топология и связи

На основе текущих данных надежно строится инвентарная топология:

```text
log
  nodes
    ports
    node info
```

Надежно построить ребра `port A -> port B` нельзя, потому что в предоставленных файлах нет явной информации о соседях, кабелях или линках между портами.

Какие связи можно было бы добавить при наличии данных:

- `port -> port`, если есть секция neighbor/link discovery;
- `host -> switch`, если есть явная таблица подключений;
- `switch -> switch`, если есть таблица межсвитчевых линков;
- эвристические связи по `LID`, `LocalPortNum`, latency и состояниям портов, но это не будет надежным источником истины.

Поэтому API возвращает графовую структуру с пустым `edges`, а не выдумывает связи.

## Локальная проверка Go

```bash
go test ./...
```

Полная локальная проверка:

```bash
make check
```

Отдельно lint:

```bash
golangci-lint run ./...
```

## Postman

В корне проекта есть коллекция `postman_collection.json`.

Перед запуском коллекции проверьте переменную `base_url`:

- `http://127.0.0.1:8080` для стандартного запуска;
- `http://127.0.0.1:18080`, если compose запущен через `PORT=18080`.

Коллекция проверяет:

- health endpoint;
- успешный импорт `log.zip`;
- метаданные лога;
- топологию;
- детали узла;
- порты узла;
- failed-сценарий для отсутствующего архива.

## Пример результата на текущем архиве

Для `data/log.zip` после импорта ожидается:

```text
nodes_count = 5
ports_count = 151
```
