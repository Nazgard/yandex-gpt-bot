# yandex-gpt-bot

Telegram-бот, который исправляет грамматические, орфографические и пунктуационные ошибки с помощью YandexGPT.

## Как работает

1. Вы присылаете боту текст, он ставит на сообщение реакцию 👀.
2. В личном чате исправленный вариант печатается по мере генерации, и её можно остановить.
3. Под готовым текстом есть свёрнутый блок «Что исправлено»: удалённое зачёркнуто, добавленное подчёркнуто. Если правки не помещаются в сообщение, они приходят файлом `Исправления.html`.

Текст до 256 символов копируется кнопкой, более длинный приходит блоком кода и копируется нажатием.

Доступ ограничен списком Telegram ID: он задаётся переменной `ALLOWED_USER_IDS`.

## Настройка

Нужны токен бота от [@BotFather](https://t.me/BotFather), а также идентификатор каталога и API-ключ Yandex Cloud с доступом к YandexGPT.

Параметры задаются переменными окружения или флагами командной строки.

| Переменная | Флаг | Назначение | По умолчанию |
|---|---|---|---|
| `TG_BOT_KEY` | `--TgBotKey` | токен Telegram-бота | |
| `YANDEX_FOLDER` | `--YandexFolder` | идентификатор каталога Yandex Cloud | |
| `YANDEX_KEY` | `--YandexKey` | API-ключ Yandex Cloud | |
| `COMPLETION_ENDPOINT` | `--CompletionEndpoint` | URL API генерации | `https://llm.api.cloud.yandex.net/foundationModels/v1/completion` |
| `MESSAGE_MAX_SIZE` | `--MessageMaxSize` | максимальная длина сообщения в символах | `4096` |
| `ALLOWED_USER_IDS` | `--AllowedUserID` (можно повторять) | Telegram ID с доступом к боту, через запятую | `2170045,980797409` |
| `ENABLED` | `--ProxyEnable` | ходить в Telegram через SOCKS5-прокси | `false` |
| `ADDR` | `--ProxyAdd` | адрес прокси, `host:port` | |
| `USER` | `--ProxyUser` | пользователь прокси | |
| `PASS` | `--ProxyPass` | пароль прокси | |

Прокси используется только для Telegram API; запросы к YandexGPT идут напрямую.

> `USER` обычно уже задана в Linux и macOS. Авторизация на прокси включается, только если заданы и пользователь, и пароль.

## Запуск

Локально (Go 1.27):

```sh
export TG_BOT_KEY=... YANDEX_FOLDER=... YANDEX_KEY=...
go run .
```

В Docker:

```sh
docker build -t yandex-gpt-bot .
docker run --rm -e TG_BOT_KEY -e YANDEX_FOLDER -e YANDEX_KEY yandex-gpt-bot
```

## Деплой

Сборка образа и отправка в Yandex Container Registry (адрес реестра указан в [Makefile](Makefile)):

```sh
make deploy
```

Зависимости лежат в `vendor/`. После их изменения выполните `go mod vendor`.
