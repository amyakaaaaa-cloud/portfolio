#!/bin/sh
# Раздельные обычные роли, как решено в «Выбор стека»: Umami не суперпользователь.
set -e
for n in site umami; do
  psql -v ON_ERROR_STOP=1 -U postgres -c "CREATE ROLE $n LOGIN PASSWORD '$POSTGRES_PASSWORD'" -c "CREATE DATABASE $n OWNER $n"
done
