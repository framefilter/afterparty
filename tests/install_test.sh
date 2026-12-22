inst(){ PATH="$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/install.sh" --non-interactive --dry-run --no-reboot \
check "ungültiger DHCP-Hostname abgelehnt" 'inst --update-key "$T/upd.pub" --config "$T/badhost" 2>&1 | grep -q "letters, digits and hyphens"'
printf 'DEVICE_NAME="HK Invoke"\nDHCP_HOSTNAME="invoke-2"\n' > "$T/noname"
check "--require-name: Standardname abgelehnt" 'inst --update-key "$T/upd.pub" --config "$T/noname" --require-name 2>&1 | grep -q "no speaker name of its own"'
printf 'DEVICE_NAME=""\n' > "$T/noname2"
check "--require-name: leerer Name abgelehnt" 'inst --update-key "$T/upd.pub" --config "$T/noname2" --require-name 2>&1 | grep -q "no speaker name of its own"'
check "--require-name: eigener Name angenommen" 'inst --update-key "$T/upd.pub" --require-name >/dev/null 2>&1'
