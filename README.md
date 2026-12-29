# Senator Connect

Android-клиент и Linux-агент для наблюдения и управления домашними машинами
(Debian-сервер и ноутбук CachyOS) из локальной сети. Снаружи доступ — только
через WireGuard в домашнюю сеть; порт агента наружу не публикуется.

## Состав репозитория

- `protocol/` — протокол v1 (`protocol.md`: кадры, канонизация подписи, коды
  ошибок, лимиты) и общие тест-векторы `testdata/vectors.json`.
- `agent/` — Linux-агент на Go 1.23: один бинарник (`linux/amd64`, `linux/arm64`),
  WebSocket/TLS на порту 8787, Ed25519-аутентификация, метрики, консоль,
  reboot/shutdown/sleep через root-helper, systemd.
- `android/` — Android-клиент (Kotlin, Jetpack Compose, minSdk 26, targetSdk 35):
  две секции «Сервер» и «Ноутбук», метрики, консоль, управление питанием.
- `docs/` — установка агента, сборка Android, ограничения.
- `.github/workflows/ci.yml` — сборка и тесты в GitHub Actions.

## Быстрый старт

Код собирается и тестируется только в GitHub Actions, не на телефоне:

- **Агент:** job `agent` — `go vet`, `go test -race`, сборка бинарников
  `linux/amd64` и `linux/arm64`; артефакт `senator-connect-agent`.
- **Android:** job `android` — `testDebugUnitTest` и `assembleDebug` (JDK 17,
  Gradle 8.10.2, Android SDK 35); артефакт `senator-connect-debug-apk`.
- Пока соответствующая папка пустая, job пропускается и остаётся зелёным.

Локально для разработки нужны Go 1.23+ и JDK 17 + Android SDK 35. Точные
команды установки и сборки появятся в `docs/agent-install.md` и
`docs/android-build.md`.

## Безопасность

Ключи агента, приватные ключи клиентов, keystore, пароли и токены в
репозиторий не коммитятся (см. `.gitignore`). Протокол аутентификации описан
в `protocol/protocol.md`; тестовые ключи в `protocol/testdata/vectors.json` —
не секреты и используются только для проверки совместимости реализации.
