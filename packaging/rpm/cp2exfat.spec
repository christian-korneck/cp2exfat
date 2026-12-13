# Spec template for the cp2exfat source RPM. GoReleaser fills in the template
# fields; everything else is plain RPM. Build the binary RPM with
#   rpmbuild --rebuild cp2exfat-VERSION.src.rpm

%global debug_package %{nil}

Name:           {{ .PackageName }}
# RPM versions cannot contain "-"; "~" sorts prereleases before releases.
Version:        {{ replace .Version "-" "~" }}
Release:        1%{?dist}
Summary:        {{ .Summary }}
License:        {{ .License }}
URL:            {{ .URL }}
Source0:        {{ .Source }}

BuildRequires:  golang >= 1.25

%description
{{ .Description }}

%prep
%autosetup -n {{ .PackageName }}-{{ .Version }}

%build
export CGO_ENABLED=0 GOFLAGS='-trimpath -mod=readonly'
go build -ldflags '-s -w' -o %{name} ./cmd/%{name}

%install
install -Dpm 0755 %{name} %{buildroot}%{_bindir}/%{name}
install -Dpm 0644 man/%{name}.1 %{buildroot}%{_mandir}/man1/%{name}.1

%check
go test ./...

%files
%license LICENSE
%doc README.md
%{_bindir}/%{name}
%{_mandir}/man1/%{name}.1*

%changelog
* {{ time "Mon Jan 2 2006" }} {{ .Maintainer }} - {{ replace .Version "-" "~" }}-1
- Release {{ .Version }}, see {{ .URL }}/releases
