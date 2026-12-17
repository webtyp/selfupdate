// Separate test module: isolates release-workflow sync test deps (gorelease, ghaction)
// so the root webtyp.com/selfupdate module stays zero-external-dependency.
module webtyp.com/selfupdate/tests

go 1.27.4

replace webtyp.com/selfupdate => ..

require (
	webtyp.com/crud v0.0.50
	webtyp.com/crypto v0.0.34
	webtyp.com/deploy v0.2.123
	webtyp.com/ghaction v0.1.2
	webtyp.com/gorelease v0.1.87
	webtyp.com/lang v0.1.25
	webtyp.com/model v0.2.35
	webtyp.com/orm v0.12.73
	webtyp.com/router v0.5.25
	webtyp.com/selfupdate v0.0.67
	webtyp.com/storage v0.2.14
	webtyp.com/time v0.6.8
	webtyp.com/update v0.0.16
	webtyp.com/view v0.6.128
)

require (
	github.com/HugoSmits86/nativewebp v1.2.1 // indirect
	github.com/disintegration/imaging v1.6.2 // indirect
	github.com/tdewolff/parse/v2 v2.25.0 // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/tools v0.52.0 // indirect
	webtyp.com/artifacts v0.1.20 // indirect
	webtyp.com/await v0.1.2 // indirect
	webtyp.com/base64 v0.0.6 // indirect
	webtyp.com/buildassets v0.0.1 // indirect
	webtyp.com/calendar v0.1.0 // indirect
	webtyp.com/color v0.1.18 // indirect
	webtyp.com/command v0.0.4 // indirect
	webtyp.com/context v0.0.23 // indirect
	webtyp.com/country v0.0.2 // indirect
	webtyp.com/css v0.4.42 // indirect
	webtyp.com/dbus v0.1.1 // indirect
	webtyp.com/ddl v0.0.66 // indirect
	webtyp.com/definitioncheck v0.0.17 // indirect
	webtyp.com/device v0.1.3 // indirect
	webtyp.com/document v0.0.5 // indirect
	webtyp.com/dom v0.13.41 // indirect
	webtyp.com/escape v0.1.0 // indirect
	webtyp.com/events v0.1.22 // indirect
	webtyp.com/fetch v0.1.34 // indirect
	webtyp.com/filepath v0.1.3 // indirect
	webtyp.com/files v0.0.4 // indirect
	webtyp.com/filetype v0.1.5 // indirect
	webtyp.com/fmt v1.0.5 // indirect
	webtyp.com/font v0.0.7 // indirect
	webtyp.com/goesm v0.1.3 // indirect
	webtyp.com/html v0.0.41 // indirect
	webtyp.com/image v0.1.30 // indirect
	webtyp.com/input v0.2.18 // indirect
	webtyp.com/js v0.1.12 // indirect
	webtyp.com/json v0.5.40 // indirect
	webtyp.com/keyring v0.2.11 // indirect
	webtyp.com/minify/v2 v2.25.1 // indirect
	webtyp.com/modfind v0.0.11 // indirect
	webtyp.com/msgtype v0.1.2 // indirect
	webtyp.com/pwa v0.2.61 // indirect
	webtyp.com/schedule v0.0.2 // indirect
	webtyp.com/securityevent v0.0.10 // indirect
	webtyp.com/sitec v0.2.139 // indirect
	webtyp.com/svg v0.3.55 // indirect
	webtyp.com/tinygo v1.0.2 // indirect
	webtyp.com/unixid v0.3.6 // indirect
	webtyp.com/webauthn v0.1.35 // indirect
	webtyp.com/widget v0.6.61 // indirect
)
