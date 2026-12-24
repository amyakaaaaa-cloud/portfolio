# Выкатка портфолио

Стек живёт в `/opt/portfolio` на сервере NetCup отдельно от TonyOS: сайт (256 МБ), Umami (448 МБ) и общий для них PostgreSQL 19 (256 МБ), без публичных портов. Caddy TonyOS ходит к сайту и Umami по сети `portfolio_web`. База портфолио — в своей закрытой сети, сеть и база TonyOS не используются.

## Обычная выкатка

Коммит должен быть в `main`, а CI — зелёным: образ публикует он.

```powershell
powershell -ExecutionPolicy Bypass -File deploy/prod.ps1 deploy
```

Порядок: образ скачан → бэкап в `/opt/portfolio/backups` → миграции → Umami → новый образ → `/healthz`. Если миграции, Umami или проверка не прошли, возвращаются прежние образ, `compose.yaml`, `Caddyfile` и `backup.sh`, команда завершается ошибкой. База при этом не откатывается: миграции только добавляют. Из дампа её восстанавливают вручную (ниже), правки после дампа пропадут. Сайт недоступен несколько секунд. Обрыв связи выкатку не прерывает, её вывод — в `/opt/portfolio/deploy.log`.

Адрес сервера и ключ в публичный репозиторий не пишем, один раз на компьютере:

```powershell
[Environment]::SetEnvironmentVariable('PORTFOLIO_SSH_HOST', 'root@АДРЕС', 'User')
```

```powershell
[Environment]::SetEnvironmentVariable('PORTFOLIO_SSH_KEY', 'ПУТЬ_К_КЛЮЧУ', 'User')
```

После этого откройте новый терминал.

## Первый запуск рядом с TonyOS

1. **DNS (владелец).** В Cloudflare записи `A` для `amiryusupov.uz`, `www` и `stats` на сервер, проксирование выключено (DNS only). Там же пересылка почты и DMARC, затем смена DNS-серверов у регистратора. Порядок — в [решении по DNS и почте](https://github.com/amyakaaaaa-cloud/portfolio/issues/18).
2. **Подкачка 2 ГБ**, один раз на сервере. Сначала `swapon --show`: если вывод не пустой, подкачка уже есть.

   ```bash
   fallocate -l 2G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile && echo '/swapfile none swap sw 0 0' >> /etc/fstab
   ```
3. **Портфолио.** `prod.ps1 deploy`. Он создаёт сеть `portfolio_web`, пароли в `/opt/portfolio/.env` и запускает стек. Предупреждение, что адрес не открывается, пока нормально.
4. **TonyOS**, только после шага 3 и когда домен уже ведёт на сервер: без сети `portfolio_web` стек TonyOS не запустится. В репозитории TonyOS:

   ```powershell
   git apply "..\Portfolio\deploy\tonyos.patch"
   ```

   Закоммитить `compose.production.yaml` и `Caddyfile`, затем `scripts/prod.ps1 deploy` TonyOS. Весь его стек коротко перезапустится. К `portfolio_web` подключается только `tony-proxy`.
5. **Вход в админку**: команда `set-password` из [README](../README.md#вход-в-админку).
6. **Проверка**: первая команда отвечает `200`, остальные — `301` на `https://amiryusupov.uz/`.

   ```bash
   for u in https://amiryusupov.uz/healthz http://amiryusupov.uz/ http://www.amiryusupov.uz/ https://www.amiryusupov.uz/; do curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' $u; done
   ```

Блок портфолио в `Caddyfile` TonyOS — копия `deploy/Caddyfile`: меняете один, меняйте и другой. Если в TonyOS изменился только `Caddyfile`, после его выкатки нужен ещё `docker compose -f compose.production.yaml restart tony-proxy` в `/opt/family`, иначе Caddy работает со старым.

## Ключ DeepSeek для Tony

Один раз на сервере, после выкатки с кнопкой «Попросить Tony». Ключ вводится без показа на экране, сайт недоступен несколько секунд. Та же команда меняет ключ:

```bash
cd /opt/portfolio && read -rsp 'DeepSeek API key: ' K && sed -i '/^DEEPSEEK_API_KEY=/d' .env && printf 'DEEPSEEK_API_KEY=%s\n' "$K" >>.env; unset K; docker compose up -d site
```

## Статистика (Umami)

Umami работает на `https://stats.amiryusupov.uz` со своей ролью и базой `umami`. Выкатка сама создаёт их, меняет стандартный пароль и добавляет сайт. Логин — `admin`, первый пароль лежит на сервере:

```bash
grep UMAMI_ADMIN_PASSWORD /opt/portfolio/.env
```

Пароль можно сменить в Umami, выкатка его не трогает.

Если правка TonyOS из первого запуска уже стоит без `stats`, порядок такой:

1. В Cloudflare добавить запись `A` для `stats` на сервер, проксирование выключено.
2. `prod.ps1 deploy` портфолио. До этого адрес не открывать: пароль ещё стандартный.
3. Скопировать блок `stats.amiryusupov.uz` из `deploy/Caddyfile` в `Caddyfile` TonyOS, выкатить TonyOS и перезапустить `tony-proxy` (команда выше).
4. Проверка: `https://stats.amiryusupov.uz/script.js` отвечает 200.
5. На каждом своём устройстве и в каждом браузере один раз войти в админку сайта, иначе ваши визиты считаются.

## Бэкапы

Контейнер `backup` раз в сутки сохраняет в `/opt/portfolio/backups` каждую базу (`site-ДАТА.dump`, `umami-ДАТА.dump`) и новые картинки (`images/`). Каждый дамп сразу читается целиком, повреждённый бэкапом не считается. Дампы старше 30 дней удаляются, но только после свежего удачного бэкапа. Неудачный повторяется через 10 минут. Перед каждой выкаткой делается ещё один.

Проверить, что последние дампы восстанавливаются (во временную базу, сайт не затрагивается). Запускать перед важными изменениями и раз в 3 месяца. Сразу после первой выкатки Umami команда ошибётся: дамп его базы появится со следующим бэкапом.

```powershell
powershell -ExecutionPolicy Bypass -File deploy/prod.ps1 restore-check
```

### Мониторинг

`/healthz` отвечает 503, если не отвечает база или последнему бэкапу больше 26 часов. GitHub Actions ([monitor.yml](../.github/workflows/monitor.yml)) открывает её каждые 30 минут, о сбое приходит письмо, если в [настройках уведомлений](https://github.com/settings/notifications) включены письма для Actions. GitHub может задержать или пропустить запуск, а после 60 дней без активности в репозитории отключает расписание: тогда его включают заново на вкладке Actions.

### Копия в OneDrive

`deploy/fetch-backup.ps1` раз в день забирает новые файлы в `OneDrive\Portfolio backups`. Если самой свежей копии больше 2 дней, показывает окно. Копии старше 35 дней удаляет, только когда есть свежая. Пока компьютер выключен, копия не обновляется, пропущенный запуск выполняется после включения. Копии не зашифрованы: в аккаунте Microsoft должен быть включён двухфакторный вход.

Настройка, один раз на компьютере:

1. Создать отдельный ключ без пароля, им нельзя ничего, кроме чтения бэкапов:

   ```powershell
   ssh-keygen -t ed25519 -f "$env:USERPROFILE\.ssh\portfolio_backup" -N '""' -C portfolio-backup
   ```
2. Скопировать `deploy/backup-user.sh` на сервер и запустить от root с открытым ключом: `bash backup-user.sh "$(cat portfolio_backup.pub)"`. Он создаёт пользователя `portfolio-backup`, которому доступен только SFTP на чтение внутри папки бэкапов.
3. Первая копия и ежедневный запуск:

   ```powershell
   powershell -ExecutionPolicy Bypass -File deploy/fetch-backup.ps1
   ```

   ```powershell
   powershell -ExecutionPolicy Bypass -File deploy/fetch-backup.ps1 -Install
   ```

## Новый сервер

Нужны: Debian с доступом root по SSH-ключу, последние `site-*.dump` и `umami-*.dump` и папка `images` из `OneDrive\Portfolio backups`. Пароли баз создаются новые, вход в админку, ключ агента и вход в Umami возвращаются вместе с базами.

1. Поставить Docker с Compose по [официальной инструкции](https://docs.docker.com/engine/install/debian/), `curl` и подкачку (шаг 2 выше).
2. Если TonyOS на сервере нет, портфолио поднимает свой Caddy на портах 80 и 443:

   ```bash
   mkdir -p /opt/portfolio && echo COMPOSE_PROFILES=caddy >> /opt/portfolio/.env
   ```

   Если TonyOS есть или будет первым, вместо этого `docker network create portfolio_web`: без этой сети он не запустится.
3. В Cloudflare поменять адрес в записях `A`, на компьютере — `PORTFOLIO_SSH_HOST`. Один раз зайти на сервер по `ssh` вручную и подтвердить его ключ: скрипт спросить не может.
4. `prod.ps1 deploy` — поднимется пустой сайт.
5. Скопировать дампы на сервер как `/opt/portfolio/restore.dump` и `/opt/portfolio/restore-umami.dump` и восстановить. **Эти команды стирают текущие базы сайта и Umami.**

   ```bash
   cd /opt/portfolio
   docker compose stop site umami
   docker compose exec -T db dropdb -U site --force site
   docker compose exec -T db createdb -U site site
   docker compose exec -T db pg_restore -U site -d site --exit-on-error < restore.dump
   docker compose exec -T db psql -U site -c 'REVOKE CONNECT, TEMPORARY ON DATABASE site FROM PUBLIC'
   docker compose exec -T db dropdb -U site --force umami
   docker compose exec -T db createdb -U site -O umami umami
   docker compose exec -T db pg_restore -U site -d umami --exit-on-error < restore-umami.dump
   docker compose up -d
   ```

   Сайт и Umami при старте сами применят миграции, которых не было в дампах.
6. Картинки: положить файлы в `/opt/portfolio/restore-images` и скопировать в том.

   ```bash
   docker run --rm -v portfolio_images:/images -v /opt/portfolio/restore-images:/from:ro alpine sh -c 'cp /from/* /images/ && chown -R 65532:65532 /images'
   ```
7. Проверка — как в шаге 6 первого запуска, плюс вход в админку и страница с картинкой.
8. Копирование в OneDrive: запустить на новом сервере `backup-user.sh` с тем же открытым ключом (шаг 2 настройки копии).

Когда TonyOS вернётся на этот сервер, свой Caddy нужно убрать до его запуска, иначе порты заняты: `docker compose rm -sf caddy`, затем удалить строку `COMPOSE_PROFILES=caddy` из `.env`.

`docker compose down -v` не запускать никогда: он удаляет базу и картинки.
