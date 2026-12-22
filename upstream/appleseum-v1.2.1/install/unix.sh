#!/bin/sh

# Keep the body together so a streamed download is parsed before installation starts.
main() {
  set -eu

  repo=hyperion-cs/appleseum
  releases_url=https://github.com/$repo/releases
  tag=${APPLESEUM_TAG:-}
  ish_launcher=${APPLESEUM_ISH_LAUNCHER:-1}
  ish_root=${APPLESEUM_ISH_ROOT:-}
  use_stdout_tty=false
  c_green='' c_yellow='' c_link='' c_run='' c_reset=''
  if [ -t 1 ] && [ "${TERM:-}" != dumb ]; then
    use_stdout_tty=true
    c_reset=$(printf '\033[0m')
    if [ -z "${NO_COLOR:-}" ]; then
      c_green=$(printf '\033[32m')
      c_yellow=$(printf '\033[33m')
      c_link=$(printf '\033[1;4;32m')
      c_run=$(printf '\033[1;32m')
    else
      c_link=$(printf '\033[1;4m')
      c_run=$(printf '\033[1m')
    fi
  fi
  use_stderr_tty=false
  c_err_red='' c_err_yellow='' c_err_reset=''
  if [ -t 2 ] && [ "${TERM:-}" != dumb ]; then
    use_stderr_tty=true
    if [ -z "${NO_COLOR:-}" ]; then
      c_err_red=$(printf '\033[31m')
      c_err_yellow=$(printf '\033[33m')
      c_err_reset=$(printf '\033[0m')
    fi
  fi
  status() {
    if [ "$use_stderr_tty" = true ]; then
      printf '\r\033[2K%s' "$*" >&2
    fi
  }
  clear_status() {
    if [ "$use_stderr_tty" = true ]; then
      printf '\r\033[2K' >&2
    fi
  }
  fail() { clear_status; printf '%s%s%s\n' "$c_err_red" "$*" "$c_err_reset" >&2; exit 1; }
  sh_quote() {
    sq_in=$1
    sq_out=
    while :; do
      case "$sq_in" in
        *\'*)
          sq_out=$sq_out${sq_in%%\'*}"'\\''"
          sq_in=${sq_in#*\'}
          ;;
        *)
          printf "'%s%s'" "$sq_out" "$sq_in"
          break
          ;;
      esac
    done
  }
  download_with_mode() (
    url=$1 out=$2 progress=$3
    case "$downloader" in
      curl)
        if [ "$progress" = true ] && [ -t 2 ]; then
          curl -fL --progress-bar --retry 3 -o "$out" "$url"
        else
          curl -fsSL --retry 3 -o "$out" "$url"
        fi
        ;;
      wget)
        attempt=0
        while :; do
          rm -f -- "$out"
          if [ "$progress" = true ] && [ -t 2 ]; then
            if wget -O "$out" "$url"; then exit 0; fi
          else
            if wget -q -O "$out" "$url"; then exit 0; fi
          fi
          attempt=$((attempt + 1))
          if [ "$attempt" -ge 4 ]; then exit 1; fi
          printf 'Download failed; retrying (%d/3)...\n' "$attempt" >&2
          sleep "$attempt"
        done
        ;;
    esac
  )
  download() { download_with_mode "$1" "$2" false; }
  download_archive() { download_with_mode "$1" "$2" true; }
  sha256() {
    if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi
  }
  start_mark='# >>> Appleseum iSH launcher >>>'
  end_mark='# <<< Appleseum iSH launcher <<<'
  profile_marker='# Managed by Appleseum installer'
  launcher_addr=127.0.0.1:27419
  launcher_godebug='madvdontneed=0,asyncpreemptoff=1'
  pid_file=${ish_root}/tmp/appleseum-ish-launcher.pid
  profile_dir=${ish_root}/etc/profile.d
  profile_file=$profile_dir/appleseum-launcher.sh

  stop_ish_launcher() {
    [ -f "$pid_file" ] || return 0
    read -r old_pid <"$pid_file" || old_pid=
    case "$old_pid" in
      ''|*[!0-9]*) return 0 ;;
    esac
    kill -TERM "$old_pid" 2>/dev/null || :
    wait_attempt=0
    while [ "$wait_attempt" -lt 2 ] && kill -0 "$old_pid" 2>/dev/null; do
      sleep 1
      wait_attempt=$((wait_attempt + 1))
    done
  }

  strip_profile_block() {
    out_file=$1
    profile_had_block=false
    [ -f "$HOME/.profile" ] || return 0
    skip=false
    while IFS= read -r line || [ -n "$line" ]; do
      if [ "$line" = "$start_mark" ]; then
        skip=true
        profile_had_block=true
        continue
      fi
      if [ "$skip" = true ]; then
        if [ "$line" = "$end_mark" ]; then
          skip=false
        fi
        continue
      fi
      printf '%s\n' "$line" >>"$out_file"
    done <"$HOME/.profile"
  }

  print_launcher_snippet() {
    printf 'if [ -x %s ]; then\n' "$quoted_dest"
    printf '  (GOMAXPROCS=1 GODEBUG=%s %s --launcher=ish </dev/null >/dev/null 2>&1 &)\n' "$launcher_godebug" "$quoted_dest"
    printf 'fi\n'
  }

  update_dot_profile() {
    mode=$1
    if [ "$mode" = remove ] && [ ! -f "$HOME/.profile" ]; then return 0; fi
    mkdir -p "$HOME"
    staged=$(mktemp "$HOME/.profile.XXXXXX")
    strip_profile_block "$staged"
    if [ "$mode" = add ]; then
      {
        printf '%s\n' "$start_mark"
        print_launcher_snippet
        printf '%s\n' "$end_mark"
      } >>"$staged"
    elif [ "$profile_had_block" != true ]; then
      rm -f -- "$staged"
      staged=
      return 0
    fi
    chmod 600 "$staged"
    mv -f -- "$staged" "$HOME/.profile"
    staged=
  }

  disable_ish_launcher() {
    status 'Stopping iSH launcher...'
    stop_ish_launcher
    rm -f -- "$pid_file"
    if [ -f "$profile_file" ]; then
      read -r first_line <"$profile_file" || first_line=
      if [ "$first_line" = "$profile_marker" ]; then
        rm -f -- "$profile_file"
      fi
    fi
    update_dot_profile remove
    clear_status
  }

  supports_ish_launcher() {
    ver=${archive#appleseum-v}
    ver=${ver%%-*}
    old_ifs=$IFS
    IFS=.
    set -- $ver
    IFS=$old_ifs
    [ "$#" -eq 3 ] || return 1
    case "$1.$2.$3" in
      *[!0-9.]*|.*|*.|*..*) return 1 ;;
    esac
    [ "$1" -gt 1 ] ||
      { [ "$1" -eq 1 ] && [ "$2" -gt 2 ]; } ||
      { [ "$1" -eq 1 ] && [ "$2" -eq 2 ] && [ "$3" -gt 0 ]; }
  }

  setup_ish_launcher() {
    quoted_dest=$(sh_quote "$dest")
    if [ -d "$profile_dir" ] && [ -w "$profile_dir" ]; then
      staged=$(mktemp "$profile_dir/.appleseum-launcher.XXXXXX")
      {
        printf '%s\n' "$profile_marker"
        print_launcher_snippet
      } >"$staged"
      chmod 644 "$staged"
      mv -f -- "$staged" "$profile_file"
      staged=
      update_dot_profile remove
    else
      update_dot_profile add
    fi

    status 'Starting iSH launcher...'
    stop_ish_launcher

    GOMAXPROCS=1 GODEBUG=$launcher_godebug "$dest" --launcher=ish </dev/null >/dev/null 2>&1 &

    launcher_url=http://$launcher_addr/health
    probe_ok=false
    probe_attempt=0
    while [ "$probe_attempt" -lt 5 ]; do
      if [ "$downloader" = curl ]; then
        if curl -fsS --max-time 1 "$launcher_url" >/dev/null 2>&1; then
          probe_ok=true
          break
        fi
      else
        if wget -q -T 1 -O /dev/null "$launcher_url" >/dev/null 2>&1; then
          probe_ok=true
          break
        fi
      fi
      probe_attempt=$((probe_attempt + 1))
      sleep 1
    done
    clear_status
    if [ "$probe_ok" = true ]; then
      printf '\n%siSH launcher is ready.%s\n' "$c_green" "$c_reset"
    else
      printf '\n%sWarning: iSH launcher did not respond on %s; restart iSH to start it.%s\n' "$c_err_yellow" "$launcher_addr" "$c_err_reset" >&2
    fi

    shortcut_url=https://www.icloud.com/shortcuts/d829e2819b2546a895799159647b5ae9
    if [ "$use_stdout_tty" = true ]; then
      printf 'One-tap launch: \033]8;;%s\033\\%sTAP HERE%s\033]8;;\033\\\n' "$shortcut_url" "$c_link" "$c_reset"
    else
      printf 'One-tap launch: %s\n' "$shortcut_url"
    fi
    printf 'Add the shortcut and pin it to your Home Screen.\n'
  }

  if [ -n "$tag" ]; then
    case "$tag" in
      *[!0-9A-Za-z._-]*|.*|*.|*..*) fail "Invalid APPLESEUM_TAG: $tag" ;;
    esac
  fi
  case "$ish_launcher" in
    0|1) ;;
    *) fail 'APPLESEUM_ISH_LAUNCHER must be 0 or 1' ;;
  esac

  kernel=$(uname -s)
  case "$kernel" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) os=$kernel ;;
  esac
  if [ "$(uname -o 2>/dev/null || :)" = Android ]; then os=android; fi
  machine=$(uname -m)
  case "$machine" in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    i[36]86) arch=386 ;;
    *) arch=$machine ;;
  esac
  case "$os-$arch" in
    # iSH on iOS/iPadOS emulates 32-bit x86 Linux.
    linux-386) target=ios-ish ;;
    linux-amd64|linux-arm64|darwin-amd64|darwin-arm64|android-arm64) target=$os-$arch ;;
    *) fail "Unsupported platform: $os/$arch" ;;
  esac

  bin_dir=${APPLESEUM_INSTALL_DIR:-$HOME/.local/bin}
  # Termux keeps user commands in PREFIX/bin, which is already on PATH.
  if [ -z "${APPLESEUM_INSTALL_DIR:-}" ] && [ -n "${TERMUX_VERSION:-}" ] && [ -n "${PREFIX:-}" ]; then
    bin_dir=$PREFIX/bin
  fi
  dest=$bin_dir/appleseum
  if [ -e "$dest" ] && [ ! -f "$dest" ]; then fail "The executable path is not a file: $dest"; fi
  # Installation only replaces the executable. The server migrates its data on startup.
  if [ -f "$dest" ]; then updating=true; else updating=false; fi

  if command -v curl >/dev/null 2>&1; then
    downloader=curl
  elif command -v wget >/dev/null 2>&1; then
    downloader=wget
    printf 'curl not found; continuing with wget...\n'
  else
    fail 'curl or wget is required'
  fi

  tmp_dir=$(mktemp -d)
  staged=
  trap 'rm -rf -- "$tmp_dir" ${staged:+"$staged"}' 0
  trap 'exit 1' HUP INT TERM

  if [ -n "$tag" ]; then
    status "Checking $tag..."
    release=$releases_url/download/$tag
  else
    status 'Checking latest release...'
    release=$releases_url/latest/download
  fi
  download "$release/SHA256SUMS" "$tmp_dir/SHA256SUMS" || fail 'Could not download release checksums'
  archive=
  while read -r sum name; do
    case "$name" in
      appleseum-v*-"$target".tar.gz)
        archive=$name expected=$sum
        break
        ;;
    esac
  done <"$tmp_dir/SHA256SUMS"
  case "$archive" in
    '') fail "The release has no archive for $target" ;;
    *[!0-9A-Za-z.-]*) fail "Unexpected archive name: $archive" ;;
  esac

  if [ -z "$tag" ]; then tag=${archive%-"$target".tar.gz}; fi
  if [ "$updating" = true ]; then action=Updating; else action=Installing; fi
  clear_status
  printf '%s %s (%s)\n' "$action" "$tag" "$target"
  if ! download_archive "$releases_url/download/$tag/$archive" "$tmp_dir/$archive"; then
    if [ "$downloader" = wget ] && [ "$target" = ios-ish ]; then
      printf "%sHint: on iSH, install curl ('apk add curl') and run the installer again.%s\n" "$c_err_yellow" "$c_err_reset" >&2
    fi
    fail "Could not download $archive"
  fi
  status 'Verifying checksum...'
  actual=$(sha256 "$tmp_dir/$archive") || fail 'sha256sum or shasum is required'
  [ "${actual%% *}" = "$expected" ] || fail 'Checksum mismatch; the existing installation was not changed'

  status 'Extracting binary...'
  mkdir -p "$bin_dir"
  staged=$(mktemp "$bin_dir/.appleseum.XXXXXX")
  tar -xzOf "$tmp_dir/$archive" appleseum >"$staged" && [ -s "$staged" ] ||
    fail "Could not extract appleseum from $archive; the existing installation was not changed"
  chmod 755 "$staged"
  mv -f -- "$staged" "$dest"
  staged=

  clear_status
  if [ "$updating" = true ]; then
    printf '%sUpdated: %s%s\n' "$c_green" "$dest" "$c_reset"
    printf 'Data was not changed. If you used --data, keep the same path when starting Appleseum.\n'
  else
    printf '%sInstalled: %s%s\n' "$c_green" "$dest" "$c_reset"
  fi

  in_ish=false
  if [ "$target" = ios-ish ] && [ -f "${ish_root}/proc/ish/version" ]; then
    in_ish=true
  fi
  launcher_enabled=false
  if [ "$in_ish" = true ]; then
    if [ "$ish_launcher" = 0 ]; then
      disable_ish_launcher
    elif supports_ish_launcher; then
      setup_ish_launcher
      launcher_enabled=true
    fi
  fi

  case ":$PATH:" in
    *":$bin_dir:"*)
      run=appleseum
      in_path=true
      ;;
    *)
      case "$dest" in
        *[!0-9A-Za-z_./-]*) run="\"$dest\"" ;;
        *) run=$dest ;;
      esac
      in_path=false
      ;;
  esac
  printf '\n'
  if [ "$launcher_enabled" = true ]; then
    printf 'Or manually:\n'
  fi
  printf '%sRun: %s%s\n' "$c_run" "$run" "$c_reset"
  if [ "$in_path" != true ]; then
    printf '%sOptional: add %s to PATH to run appleseum directly.%s\n' "$c_yellow" "$bin_dir" "$c_reset"
  fi
}

main "$@"
