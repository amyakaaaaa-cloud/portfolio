# Выкатка портфолио

Стек живёт в `/opt/portfolio` на сервере NetCup отдельно от TonyOS: сайт (256 МБ) и PostgreSQL 19 (256 МБ), без публичных портов. Caddy TonyOS ходит к сайту по сети `portfolio_web`. База портфолио — в своей закрытой сети, сеть и база TonyOS не используются.

## Обычная выкатка

Коммит должен быть в `main`, а CI — зелёным: образ публикует он.

```powershell
powershell -ExecutionPolicy Bypass -File deploy/prod.ps1 deploy
```

Порядок: образ скачан → дамп в `/opt/portfolio/backups/pre-deploy-*.dump` → миграции → новый образ → `/healthz`. Если миграции или проверка не прошли, возвращаются прежние образ, `compose.yaml` и `Caddyfile`, команда завершается ошибкой. База при этом не откатывается: миграции только добавляют. Из дампа её восстанавливают вручную (ниже), правки после дампа пропадут. Сайт недоступен несколько секунд. Обрыв связи выкатку не прерывает, её вывод — в `/opt/portfolio/deploy.log`.

Адрес сервера и ключ в публичный репозиторий не пишем, один раз на компьютере:

```powershell
[Environment]::SetEnvironmentVariable('PORTFOLIO_SSH_HOST', 'root@АДРЕС', 'User')
```

```powershell
[Environment]::SetEnvironmentVariable('PORTFOLIO_SSH_KEY', 'ПУТЬ_К_КЛЮЧУ', 'User')
```

После этого откройте новый терминал.

## Первый запуск рядом с TonyOS

1. **DNS (владелец).** В Cloudflare записи `A` для `amiryusupov.uz` и `www` на сервер, проксирование выключено (DNS only). Там же пересылка почты и DMARC, затем смена DNS-серверов у регистратора. Порядок — в [решении по DNS и почте](https://github.com/amyakaaaaa-cloud/portfolio/issues/18).
2. **Подкачка 2 ГБ**, один раз на сервере. Сначала `swapon --show`: если вывод не пустой, подкачка уже есть.

   ```bash
   fallocate -l 2G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile && echo '/swapfile none swap sw 0 0' >> /etc/fstab
   ```
3. **Портфолио.** `prod.ps1 deploy`. Он создаёт сеть `portfolio_web`, пароль базы в `/opt/portfolio/.env` и запускает стек. Предупреждение, что адрес не открывается, пока нормально.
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

## Новый сервер

Нужны: Debian с доступом root по SSH-ключу, последний дамп базы и копия картинок. Пароль базы создаётся новый, вход в админку и ключ агента возвращаются вместе с базой.

1. Поставить Docker с Compose по [официальной инструкции](https://docs.docker.com/engine/install/debian/), `curl` и подкачку (шаг 2 выше).
2. Если TonyOS на сервере нет, портфолио поднимает свой Caddy на портах 80 и 443:

   ```bash
   mkdir -p /opt/portfolio && echo COMPOSE_PROFILES=caddy >> /opt/portfolio/.env
   ```

   Если TonyOS есть или будет первым, вместо этого `docker network create portfolio_web`: без этой сети он не запустится.
3. В Cloudflare поменять адрес в записях `A`, на компьютере — `PORTFOLIO_SSH_HOST`. Один раз зайти на сервер по `ssh` вручную и подтвердить его ключ: скрипт спросить не может.
4. `prod.ps1 deploy` — поднимется пустой сайт.
5. Скопировать дамп на сервер как `/opt/portfolio/restore.dump` и восстановить. **Эти команды стирают текущую базу сайта.**

   ```bash
   cd /opt/portfolio
   docker compose stop site
   docker compose exec -T db dropdb -U site --force site
   docker compose exec -T db createdb -U site site
   docker compose exec -T db pg_restore -U site -d site --exit-on-error < restore.dump
   docker compose up -d
   ```

   Сайт при старте сам применит миграции, которых не было в дампе.
6. Картинки: положить файлы в `/opt/portfolio/restore-images` и скопировать в том.

   ```bash
   docker run --rm -v portfolio_images:/images -v /opt/portfolio/restore-images:/from:ro alpine sh -c 'cp /from/* /images/ && chown -R 65532:65532 /images'
   ```
7. Проверка — как в шаге 6 первого запуска, плюс вход в админку и страница с картинкой.

Когда TonyOS вернётся на этот сервер, свой Caddy нужно убрать до его запуска, иначе порты заняты: `docker compose rm -sf caddy`, затем удалить строку `COMPOSE_PROFILES=caddy` из `.env`.

`docker compose down -v` не запускать никогда: он удаляет базу и картинки.

До [тикета о бэкапах](https://github.com/amyakaaaaa-cloud/portfolio/issues/37) дампы лежат только на самом сервере, картинки не копируются, старые дампы не удаляются.
