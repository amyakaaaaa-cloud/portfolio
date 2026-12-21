#!/bin/sh
# gopdf and x/image cannot pick a weight from a variable font, so cut static ones.
set -e
pip install -q fonttools
mkdir -p out src app/fonts
b=https://raw.githubusercontent.com/google/fonts/main/ofl
get() { curl -fsSLg "$b/$2" -o "src/$1.ttf"; fonttools varLib.instancer "src/$1.ttf" "wght=$3" -o "app/fonts/$1.ttf" 2>/dev/null; }
get sofia 'sofiasansextracondensed/SofiaSansExtraCondensed%5Bwght%5D.ttf' 900 &
get golos 'golostext/GolosText%5Bwght%5D.ttf' 400 &
wait
ls -l src app/fonts
