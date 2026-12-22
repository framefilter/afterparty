#!/bin/sh
# Version dieses Stands, die eine Quelle für Programm (Geräteinfo), VERSION und Paketnamen: git describe nur über
# Release-Tags (v…), damit Arbeits-Tags nie als Version erscheinen; ohne git "dev".
git -C "$(dirname "$0")/.." describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || echo dev
