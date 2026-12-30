# Установка агента Senator Connect (Debian / CachyOS)

Агент — один статический бинарник `senator-connect-agent` (Go 1.23, `CGO_ENABLED=0`,
Linux amd64/arm64) и systemd-юнит, работающий от пользователя `senator`.
Порт WebSocket — `8787/tcp` (TLS + Ed25519). Наружу порт не публикуется: доступ
только из домашней LAN или через WireGuard/VPN.

Ниже примеры для пользователя `senator`. Если сервис работает под другим
пользователем, замените `senator` в unit-файле и в `sudoers.snippet`.

## 1. Бинарник

### Вариант A: готовый из GitHub Actions (рекомендуется для Debian 12)

В Actions собираются `senator-connect-agent-linux-amd64` и `-linux-arm64`
(артефакт `senator-connect-agent`). Скачайте нужный файл из последнего зелёного
run в разделе Actions репозитория `senator-30003/senator-connect` и скопируйте
на сервер, затем:

```sh
sudo install -o root -g root -m 0755 senator-connect-agent-linux-amd64 \
  /usr/local/bin/senator-connect-agent
senator-connect-agent version
```

### Вариант B: собрать на машине

Нужен Go 1.23+. На CachyOS: `sudo pacman -S --needed go`. На Debian 12
`golang-go` может быть старее — тогда используйте вариант A или поставьте
Go 1.23+ вручную.

```sh
git clone https://github.com/senator-30003/senator-connect.git
cd senator-connect/agent
CGO_ENABLED=0 go build -trimpath -o senator-connect-agent ./cmd/senator-agent
sudo install -o root -g root -m 0755 senator-connect-agent /usr/local/bin/senator-connect-agent
```

## 2. Инициализация (под пользователем сервиса)

Выполняйте от `senator` (не от root), чтобы файлы легли в его домашний каталог:

```sh
senator-connect-agent init
```

Команда создаёт (не перезаписывая существующие):

- `/home/senator/.local/state/senator-connect/agent.key` — Ed25519 seed (идентичность агента для auth/pairing по протоколу v1), `0600`;
- `/home/senator/.local/state/senator-connect/tls.key` — ECDSA P-256 ключ для TLS (PKCS#8 PEM), `0600`;
- `/home/senator/.local/state/senator-connect/agent.crt` — self-signed X.509 на ECDSA P-256 на 10 лет (`KeyUsageDigitalSignature`, `ExtKeyUsageServerAuth`, SAN с hostname и локальными IP), `0600`;
- `/home/senator/.config/senator-connect/config.json` — пример конфига, `0600`.

Проверьте конфиг: `listen` (`0.0.0.0:8787` по умолчанию), `mounts` (`["/"]`),
`exec_enabled`, `allow_power` (`reboot`, `shutdown`, `sleep` — можно сузить),
`exec_workdir`, `power_helper`. Ключи и сертификат не копируйте в git и не
пересылайте: при потере state-каталога сертификат сменится и потребуется
повторная привязка.

Повторный запуск `init` идемпотентен: существующие `agent.key`, `tls.key` и
подходящий к `tls.key` ECDSA-сертификат не перезаписываются. Если `agent.key` —
старый Ed25519-ключ, а `agent.crt` — старый self-signed сертификат на Ed25519
(такой TLS-сертификат не принимает Android/Conscrypt), `init` создаёт `tls.key`
(ECDSA P-256) и перегенерирует `agent.crt` на ECDSA, не меняя Ed25519-ключ
`agent.key`.

## 3. Root-хелпер питания и sudoers

Хелпер принимает ровно один аргумент `reboot|shutdown|sleep` (без аргументов
клиента) и вызывает штатные `/sbin/reboot`, `/sbin/shutdown -h now`,
`/usr/bin/systemctl suspend`.

```sh
sudo install -o root -g root -m 0755 agent/deploy/senator-connect-power \
  /usr/local/libexec/senator-connect-power
sudo install -o root -g root -m 0440 agent/deploy/sudoers.snippet \
  /etc/sudoers.d/senator-connect
sudo visudo -c -f /etc/sudoers.d/senator-connect
sudo visudo -c
```

Проверка без выполнения действия (должно быть `exit 2`):

```sh
/usr/local/libexec/senator-connect-power bogus; echo $?
sudo -n /usr/local/libexec/senator-connect-power; echo $?
```

Второй вызов должен вернуть код 2 (использование), а не запрос пароля: это
значит, что sudoers настроен.

## 4. systemd

```sh
sudo install -o root -g root -m 0644 agent/deploy/senator-connect-agent.service \
  /etc/systemd/system/senator-connect-agent.service
sudo systemctl daemon-reload
sudo systemctl enable --now senator-connect-agent
systemctl status senator-connect-agent --no-pager
journalctl -u senator-connect-agent -n 50 --no-pager
```

Юнит запускает `/usr/local/bin/senator-connect-agent run` от `senator`, с
`Restart=on-failure` и `UMask=0077`. `NoNewPrivileges=no` оставлен осознанно:
агент вызывает `sudo -n` для хелпера питания.

## 5. Firewall: 8787 только LAN/VPN

Не открывайте порт в интернет и не делайте port-forward на роутере. Разрешите
подсеть домашней LAN и/или VPN-интерфейса WireGuard. Замените пример подсети
`192.168.1.0/24` на свою.

- ufw (Debian, при необходимости `sudo apt install ufw`):

```sh
sudo ufw allow from 192.168.1.0/24 to any port 8787 proto tcp
sudo ufw status verbose
```

- firewalld (если используется на CachyOS):

```sh
sudo firewall-cmd --permanent --add-rich-rule='rule family="ipv4" source address="192.168.1.0/24" port port="8787" protocol="tcp" accept'
sudo firewall-cmd --reload
```

Проверьте, что порт слушается и не смотрит наружу:

```sh
ss -tlnp | grep 8787
```

## 6. Привязка телефона (pair)

Сервис уже должен быть запущен. На сервере под пользователем `senator`:

```sh
senator-connect-agent pair
```

Команда напечатает 12-символьный код Crockford Base32 (TTL 5 минут) и будет
ждать привязку. В приложении Senator Connect укажите адрес машины в LAN/VPN,
порт `8787` и этот код. После подтверждения на сервере появится имя
устройства, а `pair` завершится с кодом 0. Код одноразовый: при ошибке,
истечении TTL или отмене (Ctrl+C) запустите `pair` заново. На диск пишется
только SHA-256 кода (`pair-code.json` в state-каталоге, `0600`), сам код — нет.
Привязанные ключи хранятся в `clients.json` (атомарная запись, `0600`, бэкап `.bak`).

## 7. Обновление

```sh
sudo install -o root -g root -m 0755 новый-бинарник /usr/local/bin/senator-connect-agent
sudo systemctl restart senator-connect-agent
```

State-каталог (`agent.key`, `tls.key`, `agent.crt`, `clients.json`) не трогайте —
привязки сохранятся. Если меняли `config.json`, достаточно `restart`.

Если агент раньше создавал TLS-сертификат на Ed25519 (в state-каталоге только
`agent.key` и `agent.crt`, без `tls.key`), после установки нового бинарника
выполните от `senator`:

```sh
senator-connect-agent init
sudo systemctl restart senator-connect-agent
```

`init` сохранит Ed25519 `agent.key` (идентичность и привязки в `clients.json`
не меняются), создаст `tls.key` (ECDSA P-256) и перегенерирует `agent.crt`.
SHA-256 сертификата изменится, поэтому старый профиль в приложении не пройдёт
pinning: удалите профиль в приложении, выполните `senator-connect-agent pair`
и привяжитесь заново. Если же `tls.key` и `agent.crt` уже ECDSA P-256, `init`
ничего не меняет и перепривязка не нужна.

## Особенности CachyOS (Arch-based)

- Go ставится пакетом `go`; `systemctl suspend` доступен из коробки; пути
  `/sbin/*` ведут на `/usr/bin/*`.
- Firewall зависит от установленного: если используется `ufw` — команды выше;
  если `firewalld`/`nftables` — добавьте правило для 8787 только для LAN/VPN.
- Хелпер и sudoers ставятся теми же командами; после правки unit — `daemon-reload`.

## Диагностика

- Сервис не стартует: `journalctl -u senator-connect-agent -n 100 --no-pager`.
- Телефон не подключается: проверьте firewall (`ss -tlnp | grep 8787`), что
  телефон в той же LAN/VPN, и что `pair` был запущен на сервере.
- `power` возвращает `power_denied` — действие не в `allow_power`; `power_failed`
  — проверьте права хелпера и `sudo -n /usr/local/libexec/senator-connect-power`.
- `exec` возвращает `exec_denied` — в конфиге `exec_enabled: false`.
- После удаления state-каталога старый профиль в приложении не пройдёт pinning:
  удалите профиль в приложении и привяжите заново.
