#!/bin/sh
set -eu
LC_ALL=C
export LC_ALL

if [ $# -ne 1 ] || [ "$1" = --help ]; then
  echo "Usage: outside-files.sh PAGE
Lists the files outside PAGE, an HTML page or an SVG, that opening it would load." >&2
  exit 2
fi
if [ ! -f "$1" ] || [ ! -r "$1" ]; then
  echo "outside-files.sh: can't read the file $1" >&2
  exit 2
fi

awk '
function clean(address) {
  gsub(/[\t\r\n]/, "", address)
  gsub(/&amp;|&#38;|&#[xX]26;/, "\\&", address)
  gsub(/&#47;|&#[xX]2[fF];|&sol;/, "/", address)
  gsub(/&#58;|&#[xX]3[aA];|&colon;/, ":", address)
  gsub(/[\001-\037\177]/, " ", address)
  sub(/^ +/, "", address)
  sub(/ +$/, "", address)
  return address
}

function found(kind, address) {
  address = clean(address)
  if (address == "" || address ~ /^#/ || tolower(substr(address, 1, 11)) ~ /^(data|blob|about|javascript):/)
    return
  if ((kind, address) in seen)
    return
  seen[kind, address] = 1
  count++
  if (length(address) > 300)
    address = substr(address, 1, 300) "..."
  printf "line %d: %s %s\n", at, kind, address
}

function imported(address) {
  if (address ~ /^(\.?\.?\/|[hH][tT][tT][pP][sS]?:)/)
    found("script", address)
}

function quoted(text,    end) {
  end = index(substr(text, 2), substr(text, 1, 1))
  if (end == 0) {
    after = ""
    return ""
  }
  after = substr(text, end + 2)
  return substr(text, 2, end - 1)
}

function bare(text, stop) {
  sub(/^[ \t\r\n\f]+/, "", text)
  if (text ~ /^["\047]/)
    return quoted(text)
  if (!match(text, stop)) {
    after = ""
    return text
  }
  after = substr(text, RSTART)
  return substr(text, 1, RSTART - 1)
}

function styles(text,    token, font, end) {
  while (match(text, /\/\*|["\047}]|@[iI][mM][pP][oO][rR][tT]|@[fF][oO][nN][tT]-[fF][aA][cC][eE]|[uU][rR][lL]\(/)) {
    token = tolower(substr(text, RSTART, RLENGTH))
    if (token == "\"" || token == "\047") {
      quoted(substr(text, RSTART))
      text = after
      continue
    }
    text = substr(text, RSTART + RLENGTH)
    if (token == "/*") {
      end = index(text, "*/")
      text = end ? substr(text, end + 2) : ""
    } else if (token == "}") {
      font = 0
    } else if (token == "@font-face") {
      font = 1
    } else if (token == "url(") {
      found(font ? "font" : "image", bare(text, "[)]"))
      text = after
    } else {
      sub(/^[ \t\r\n\f]*([uU][rR][lL]\()?/, "", text)
      found("stylesheet", bare(text, "[);]"))
      text = after
    }
  }
}

function imports(text,    mark) {
  while (match(text, /(^|[^A-Za-z0-9_$.])(import|export)([ \t\r\n]*[(]?[ \t\r\n]*|[ \t\r\n]*[{*][^"\047();=]*|[ \t\r\n]+[A-Za-z_$][^"\047();=]*)["\047]/)) {
    text = substr(text, RSTART + RLENGTH - 1)
    imported(quoted(text))
    text = after
  }
}

function mapped(text) {
  while (match(text, /:[ \t\r\n]*"/)) {
    text = substr(text, RSTART + RLENGTH - 1)
    imported(quoted(text))
    text = after
  }
}

function set(text,    address) {
  while (1) {
    sub(/^[ \t\r\n\f,]+/, "", text)
    if (text == "")
      return
    address = match(text, /[ \t\r\n\f]/) ? substr(text, 1, RSTART - 1) : text
    text = substr(text, length(address) + 1)
    if (address ~ /,$/)
      sub(/,+$/, "", address)
    else
      sub(/^[^,]*/, "", text)
    found("image", address)
  }
}

function attributes(    name) {
  while (1) {
    sub(/^[ \t\r\n\f\/]+/, "", rest)
    if (rest == "")
      return 0
    if (rest ~ /^>/) {
      rest = substr(rest, 2)
      return 1
    }
    match(substr(rest, 2), /[ \t\r\n\f\/>=]/)
    if (RSTART == 0)
      return 0
    name = tolower(substr(rest, 1, RSTART))
    if (match(rest, /^[^ \t\r\n\f\/>=]+[ \t\r\n\f]*=[ \t\r\n\f]*/)) {
      after = substr(rest, RLENGTH + 1)
      if (after == "" || after ~ /^["\047]/ && index(substr(after, 2), substr(after, 1, 1)) == 0)
        return 0
      value = bare(after, "[ \t\r\n\f>]")
    } else {
      after = substr(rest, length(name) + 1)
      value = ""
    }
    rest = after
    if (!(name in given))
      given[name] = value
  }
}

function runs(type) {
  return type == "" || type == "module" || type ~ /(java|ecma)script$/
}

function loads(    rel, type, href) {
  type = tolower(clean(given["type"]))
  href = ("href" in given) ? given["href"] : given["xlink:href"]
  if (tag == "script" && runs(type)) {
    found("script", given["src"])
    found("script", href)
  } else if (tag == "link") {
    rel = " " tolower(clean(given["rel"])) " "
    if (rel ~ / stylesheet /)
      found("stylesheet", href)
    else if (rel ~ / (modulepreload|preload|prefetch) /)
      found("preload", href)
  } else if (tag == "?xml-stylesheet") {
    found("stylesheet", href)
  } else if (tag == "img" || tag == "input" && type == "image") {
    found("image", given["src"])
    set(given["srcset"])
  } else if (tag == "image" || tag == "use" || tag == "feimage") {
    found("image", href)
  } else if (tag == "audio" || tag == "video" || tag == "source" || tag == "track") {
    found("media", given["src"])
    found("image", given["poster"])
    set(given["srcset"])
  } else if (tag == "iframe" || tag == "frame" || tag == "embed") {
    if (!("srcdoc" in given))
      found("frame", given["src"])
  } else if (tag == "object") {
    found("frame", given["data"])
  }
  if (tag != "script")
    found("image", given["background"])
  styles(clean(given["style"]))
}

function ends(text) {
  return tolower(substr(text, 1, length(inside) + 1)) == "/" inside &&
    substr(text, length(inside) + 2, 1) ~ /^[ \t\r\n\f\/>]?$/
}

function close_text(    type) {
  at = opened
  type = tolower(clean(given["type"]))
  if (inside == "style")
    styles(held)
  else if (inside == "script" && type == "importmap")
    mapped(held)
  else if (inside == "script" && runs(type))
    imports(held)
  inside = held = ""
}

function past_comment(text,    end) {
  end = index(text, "-->")
  comment = end == 0
}

BEGIN { RS = "<"; line = 1 }

{
  start = line
  line += gsub(/\n/, "\n")
}

NR == 1 { next }

comment { past_comment($0); next }

inside != "" {
  if (!ends($0)) {
    held = held "<" $0
    next
  }
  close_text()
}

pending {
  rest = rest "<" $0
}

!pending {
  if ($0 ~ /^!--/) {
    past_comment(substr($0, 4))
    next
  }
  if ($0 !~ /^[A-Za-z?]/)
    next
  match($0 " ", /[ \t\r\n\f\/>]/)
  tag = tolower(substr($0, 1, RSTART - 1))
  rest = substr($0, RSTART)
  split("", given)
  opened = start
}

{
  pending = !attributes()
  if (pending)
    next
  at = opened
  loads()
  if (tag ~ /^(script|style|textarea|title)$/) {
    inside = tag
    held = rest
  }
}

END {
  if (inside != "")
    close_text()
  if (pending)
    printf "line %d: the tag %s never ends, so nothing after it is read. Close its quotes and its >.\n", opened, tag
  if (comment)
    print "A comment never ends, so nothing after its start is read. Close it with -->."
  if (count == 0)
    print "No outside files found."
  else
    printf "Outside files found: %d.\n", count
  print "This reads the page as text. It can\047t see what a script loads as it runs, what a listed file loads in turn, or what an iframe\047s srcdoc loads."
}
' <"$1"
