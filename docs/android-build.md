# Сборка Android-клиента Senator Connect

Android-приложение собирается **только в GitHub Actions** (job `Android client` в
`.github/workflows/ci.yml`). На телефоне компилировать не нужно.

## Что делает job `Android client`

- JDK 17 (Temurin), Gradle 8.10.2, Android SDK: `platforms;android-35`,
  `build-tools;35.0.0`.
- `gradle --no-daemon testDebugUnitTest assembleDebug` в каталоге `android/`.
- Загружает артефакт `senator-connect-debug-apk`
  (`android/app/build/outputs/apk/debug/app-debug.apk`).

Запускается на `push` в `main`, на `pull_request` и вручную через
`Actions → CI → Run workflow` (можно выбрать ветку, например `android`).

Версии зафиксированы в `android/gradle/libs.versions.toml`: AGP 8.7.3,
Kotlin 2.0.21, Compose BOM 2024.12.01, OkHttp 4.12.0, lifecycle 2.8.7,
minSdk 26, compileSdk/targetSdk 35. Gradle 8.10.2 в workflow совместим с AGP 8.7.x.

## Где взять APK

1. Открыть репозиторий на GitHub → вкладка **Actions**.
2. Выбрать зелёный запуск `CI` (ветка `main` или `android`).
3. Внизу страницы запуска — блок **Artifacts** → скачать
   `senator-connect-debug-apk` (это zip).
4. Распаковать zip — внутри `app-debug.apk`.

Если запуск не зелёный, шаг `Test and assemble debug APK` покажет ошибку
компиляции или тестов; артефакт появляется только после успешной сборки.

## Установка на телефон

APK подписан стандартным debug-ключом — этого достаточно для личной установки
и тестов. Release-подпись в CI пока не настроена (позже — через GitHub Secrets,
в репозиторий ключи не кладутся).

- Через ADB: `adb install -r app-debug.apk`.
- Без компьютера: скачать zip на телефон, распаковать, открыть `app-debug.apk`
  и разрешить установку из этого источника (приложение «Файлы»/архиватор).
- Через MargyCode на телефоне: открыть скачанный `app-debug.apk` и установить
  (приложение запросит подтверждение).

После установки на рабочем столе появится **Senator Connect**. Приложение
работает только по `wss://` (cleartext запрещён), профили хранятся в
`files/profiles.enc`, зашифрованы AES-256-GCM ключом из Android Keystore,
резервное копирование отключено (`allowBackup=false`).

## Что проверяется тестами

`testDebugUnitTest` — JVM-тесты без Android-устройства:

- `proto`: кодирование/декодирование кадров, битый JSON, лимиты кадров и `exec`,
  каноническая строка подписи, `proof`, векторы из `protocol/testdata/vectors.json`.
- `crypto`: Ed25519 на тест-векторах, подписи `pair`/`auth`, SHA-256 примера сертификата.
- `data`: `ProfileStore` с фейковым шифром — сохранение/загрузка/удаление слотов,
  битый файл, атомарная запись, отсутствие открытого seed в файле.
- `vm`: `DeviceViewModel` и консоль с фейковым транспортом — подключение, метрики
  раз в 2 с, обрыв и backoff 1→2→5→10 с, фатальная ошибка без цикла, power
  с подтверждением/таймаутом, консоль с защитой от повторной отправки и таймаутом.

UI компилируется в `assembleDebug`; полноценный ручной смоук-сценарий
(секции «Сервер»/«Ноутбук», привязка, консоль, поворот экрана) выполняется на
телефоне после установки APK. Instrumented-тестов в CI нет — эмулятор в Actions
не поднимается.

## Безопасность

- В workflow нет секретов, токенов и адресов: только `GITHUB_TOKEN` для checkout.
- Приложение не хранит ключи и пароли в открытом виде; приватный Ed25519 seed
  лежит только внутри зашифрованного файла профилей.
- Не публикуйте debug-APK как релиз: он подписан отладочным ключом.
