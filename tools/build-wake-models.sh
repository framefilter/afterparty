[[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo "ERROR: cannot determine the revision of $repo" >&2; exit 1; }
echo "Wake word models: $repo @ $commit"
  [[ $w =~ ^[a-z0-9_]{1,40}$ ]] || { echo "ERROR: invalid name $w" >&2; exit 1; }
      { echo "ERROR: download $url" >&2; exit 1; }
