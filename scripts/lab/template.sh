#!/bin/sh
# The lab's Alpine template. Sourced after lib.sh and builder.sh.
#
# Proxmox's Alpine template has no SSH server, and the API cannot run a
# command in a container, so the harness could do nothing in one. The lab
# template is the official one plus an SSH server and nothing else: it is
# made in the builder from the file Proxmox publishes, and uploaded to the
# lab host's template storage under a name that carries the harness's tag.
# It is made once and found again by its name.

# lab_alpine_template BUILDER_ADDRESS: prints the volume id of the lab
# template, making and uploading it when the storage does not hold it yet.
lab_alpine_template() {
  [ -n "${LAB_TEMPLATE_ALPINE:-}" ] || die "LAB_TEMPLATE_ALPINE is not set in .env.lab"
  template_storage=${LAB_TEMPLATE_ALPINE%%:*}
  template_official=${LAB_TEMPLATE_ALPINE##*/}
  template_name=$LAB_TAG-$template_official
  template_volume=$template_storage:vztmpl/$template_name

  template_have=$(api GET "/nodes/$LAB_NODE/storage/$template_storage/content?content=vztmpl") ||
    die "cannot list the templates of $template_storage"
  case $template_have in
  *"\"$template_volume\""*)
    printf '%s\n' "$template_volume"
    return 0
    ;;
  esac

  say "making the lab template $template_name"
  lab_ssh "$1" "sh /src/scripts/lab/template-build.sh $(quote "$template_official" "$template_name")" >&2
  lab_ssh "$1" "cat /tmp/$template_name" >"$LAB_STATE/$template_name"
  upid=$(api POST "/nodes/$LAB_NODE/storage/$template_storage/upload" \
    --max-time 600 --form content=vztmpl --form "filename=@$LAB_STATE/$template_name") ||
    die "cannot upload the lab template: $upid"
  wait_task "$(printf '%s' "$upid" | json_field data)"
  rm -f "$LAB_STATE/$template_name"
  printf '%s\n' "$template_volume"
}
