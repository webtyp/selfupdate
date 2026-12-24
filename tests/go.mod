// Separate test module: isolates release-workflow sync test deps (gorelease, ghaction)
// so the root webtyp.com/selfupdate module stays zero-external-dependency.
module webtyp.com/selfupdate/tests

go 1.27.4

replace webtyp.com/selfupdate => ..

require (
	webtyp.com/crud v0.0.65
	webtyp.com/crypto v0.0.34
	webtyp.com/ddl v0.0.69
	webtyp.com/deploy v0.2.128
	webtyp.com/ghaction v0.1.2
	webtyp.com/gorelease v0.1.128
	webtyp.com/lang v0.1.30
	webtyp.com/model v0.2.39
	webtyp.com/orm v0.12.87
	webtyp.com/router v0.5.31
	webtyp.com/selfupdate v0.0.77
	webtyp.com/sqlite v0.3.56
	webtyp.com/storage v0.2.17
	webtyp.com/time v0.6.10
	webtyp.com/update v0.0.20
	webtyp.com/view v0.6.145
	webtyp.com/vm v0.0.2
)

require (
	github.com/HugoSmits86/nativewebp v1.2.1 // indirect
	github.com/anchore/go-lzo v0.1.0 // indirect
	github.com/cenkalti/backoff/v5 v5.0.3 // indirect
	github.com/disintegration/imaging v1.6.2 // indirect
	github.com/diskfs/go-diskfs v1.9.6 // indirect
	github.com/djherbis/times v1.6.0 // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/elliotwutingfeng/asciiset v0.0.0-20260129054604-cfde2086bc57 // indirect
	github.com/go-acme/lego/v4 v4.35.2 // indirect
	github.com/go-jose/go-jose/v4 v4.1.4 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/klauspost/compress v1.20.3 // indirect
	github.com/mattn/go-isatty v0.0.23 // indirect
	github.com/miekg/dns v1.1.72 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/pierrec/lz4/v4 v4.1.26 // indirect
	github.com/pkg/xattr v0.4.12 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/sirupsen/logrus v1.9.4 // indirect
	github.com/smallstep/truststore v0.13.0 // indirect
	github.com/tdewolff/parse/v2 v2.25.0 // indirect
	github.com/ulikunitz/xz v0.5.15 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/tools v0.53.0 // indirect
	howett.net/plist v1.0.0 // indirect
	modernc.org/libc v1.74.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.11.0 // indirect
	modernc.org/sqlite v1.54.0 // indirect
	webtyp.com/appkitc v0.0.179 // indirect
	webtyp.com/artifacts v0.1.20 // indirect
	webtyp.com/await v0.1.3 // indirect
	webtyp.com/base64 v0.0.6 // indirect
	webtyp.com/buildassets v0.0.1 // indirect
	webtyp.com/calendar v0.1.1 // indirect
	webtyp.com/color v0.1.25 // indirect
	webtyp.com/command v0.0.4 // indirect
	webtyp.com/components v0.8.111 // indirect
	webtyp.com/context v0.0.25 // indirect
	webtyp.com/country v0.0.10 // indirect
	webtyp.com/css v0.4.50 // indirect
	webtyp.com/dbus v0.1.1 // indirect
	webtyp.com/definitioncheck v0.0.20 // indirect
	webtyp.com/device v0.1.7 // indirect
	webtyp.com/document v0.0.7 // indirect
	webtyp.com/dom v0.13.48 // indirect
	webtyp.com/env v0.1.13 // indirect
	webtyp.com/escape v0.1.0 // indirect
	webtyp.com/events v0.1.24 // indirect
	webtyp.com/fetch v0.1.36 // indirect
	webtyp.com/filepath v0.1.3 // indirect
	webtyp.com/files v0.0.4 // indirect
	webtyp.com/filetype v0.1.5 // indirect
	webtyp.com/fmt v1.0.6 // indirect
	webtyp.com/font v0.0.8 // indirect
	webtyp.com/git v0.0.16 // indirect
	webtyp.com/gobuild v0.0.29 // indirect
	webtyp.com/goesm v0.1.3 // indirect
	webtyp.com/gorun v0.0.29 // indirect
	webtyp.com/html v0.0.42 // indirect
	webtyp.com/image v0.1.40 // indirect
	webtyp.com/input v0.2.24 // indirect
	webtyp.com/js v0.1.15 // indirect
	webtyp.com/json v0.5.40 // indirect
	webtyp.com/keyring v0.2.17 // indirect
	webtyp.com/minify/v2 v2.25.1 // indirect
	webtyp.com/modfind v0.0.12 // indirect
	webtyp.com/msgtype v0.1.2 // indirect
	webtyp.com/pwa v0.2.75 // indirect
	webtyp.com/schedule v0.0.4 // indirect
	webtyp.com/securityevent v0.0.15 // indirect
	webtyp.com/server v0.2.179 // indirect
	webtyp.com/sitec v0.2.165 // indirect
	webtyp.com/sqlt v0.0.36 // indirect
	webtyp.com/svg v0.3.56 // indirect
	webtyp.com/tinygo v1.0.2 // indirect
	webtyp.com/unixid v0.3.9 // indirect
	webtyp.com/widget v0.6.61 // indirect
)
