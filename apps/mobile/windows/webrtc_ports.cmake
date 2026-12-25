# The app's WebRTC on Windows opens no TCP ports for calls: listening on one makes Windows Firewall ask
# in the middle of the first call, and Asterisk's audio uses UDP alone. flutter_webrtc reads
# tcpCandidatePolicy on every other system but not in its C++ part, so that part is built from a copy
# with these lines added. The package itself stays as pub installed it.
get_target_property(webrtc_sources flutter_webrtc_plugin SOURCES)
get_target_property(webrtc_dir flutter_webrtc_plugin SOURCE_DIR)
set(webrtc_base "../common/cpp/src/flutter_webrtc_base.cc")
set(webrtc_copy "${CMAKE_BINARY_DIR}/webrtc_ports/flutter_webrtc_base.cc")
file(READ "${webrtc_dir}/${webrtc_base}" webrtc_code)
set(webrtc_place "  // maxIPv6Networks\n")
string(REPLACE "${webrtc_place}" "  // tcpCandidatePolicy
  it = map.find(EncodableValue(\"tcpCandidatePolicy\"));
  if (it != map.end() && TypeIs<std::string>(it->second) &&
      GetValue<std::string>(it->second) == \"disabled\") {
    conf.tcp_candidate_policy = TcpCandidatePolicy::kTcpCandidatePolicyDisabled;
  }

${webrtc_place}" webrtc_changed "${webrtc_code}")
list(FIND webrtc_sources "${webrtc_base}" webrtc_at)
if(webrtc_changed STREQUAL webrtc_code OR webrtc_at EQUAL -1)
  message(FATAL_ERROR "flutter_webrtc changed: look whether its C++ part reads tcpCandidatePolicy now, "
    "and take windows/webrtc_ports.cmake out or adapt it")
endif()
file(CONFIGURE OUTPUT "${webrtc_copy}" CONTENT "${webrtc_changed}" @ONLY)
list(REMOVE_AT webrtc_sources ${webrtc_at})
list(APPEND webrtc_sources "${webrtc_copy}")
set_target_properties(flutter_webrtc_plugin PROPERTIES SOURCES "${webrtc_sources}")
