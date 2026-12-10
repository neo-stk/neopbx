# The rpm of the desktop app (package.sh fills the tree in %{stage}).
Name:           neopbx-desktop
Version:        %{pkg_version}
Release:        1
Summary:        NeoPBX for the desktop
License:        AGPL-3.0-or-later
URL:            https://neopbx.org
# The system's libraries the program and its plugins link; the GL ones
# Flutter opens at run time.
Requires:       gtk3
Requires:       libGLESv2.so.2()(64bit)
Requires:       libEGL.so.1()(64bit)
Recommends:     pipewire-pulseaudio
Recommends:     xdg-utils
AutoProv:       no
# What the bundle brings itself, and the JVM only Android's jni opens.
%global __requires_exclude ^(libflutter_linux_gtk|libapp|lib[a-z_]*_plugin|libwebrtc|libdartjni|libjvm)\.so.*$

%description
Calls, team, recent calls, voicemail and chat of a NeoPBX phone system, at the
edge of the screen.

%install
cp -a %{stage}/. %{buildroot}/

%files
/opt/neopbx
/usr/bin/neopbx
/usr/share/applications/org.neopbx.app.desktop
/usr/share/icons/hicolor/256x256/apps/org.neopbx.app.png

%post
update-desktop-database -q /usr/share/applications >/dev/null 2>&1 || :

%postun
update-desktop-database -q /usr/share/applications >/dev/null 2>&1 || :
