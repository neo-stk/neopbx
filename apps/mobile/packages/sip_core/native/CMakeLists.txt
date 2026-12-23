# The sipcore facade (a shared library for Dart's FFI) and its command line
# tool, linked against what build.sh installed into the prefix: baresip with
# its modules built in, libre, Opus, libg722 and OpenSSL.
cmake_minimum_required(VERSION 3.18)
project(sipcore C)

set(CMAKE_C_STANDARD 11)
set(CMAKE_C_VISIBILITY_PRESET hidden)
find_package(Threads REQUIRED)
find_package(OpenSSL REQUIRED)
# libre's package sets RE_DEFINITIONS (system, features) and RE_LIBS (the
# system libraries it needs), the same way baresip's build uses it.
find_package(re CONFIG REQUIRED)

set(SIPCORE_TARGET "" CACHE STRING "build.sh target")
set(SIPCORE_MODULES "" CACHE STRING "baresip modules")

find_path(BARESIP_INCLUDE baresip.h REQUIRED)
find_path(RE_INCLUDE re.h PATH_SUFFIXES re REQUIRED)
find_library(BARESIP_LIB NAMES baresip libbaresip REQUIRED)
find_library(RE_LIB NAMES re libre re-static REQUIRED)
find_library(OPUS_LIB NAMES opus REQUIRED)
find_library(G722_LIB NAMES libg722.a g722 REQUIRED)
find_library(SPEEXDSP_LIB NAMES libspeexdsp.a speexdsp REQUIRED)

set(defs ${RE_DEFINITIONS})
set(libs ${BARESIP_LIB} ${RE_LIB} ${OPUS_LIB} ${G722_LIB} ${SPEEXDSP_LIB}
	OpenSSL::SSL OpenSSL::Crypto Threads::Threads ${RE_LIBS})

if(SIPCORE_TARGET MATCHES "^linux")
	find_package(ALSA)
	find_library(PULSE_LIB pulse)
	if(ALSA_FOUND AND SIPCORE_MODULES MATCHES "alsa")
		list(APPEND libs ALSA::ALSA)
	endif()
	if(PULSE_LIB AND SIPCORE_MODULES MATCHES "pulse")
		list(APPEND libs ${PULSE_LIB})
	endif()
	list(APPEND libs m dl)
elseif(SIPCORE_TARGET MATCHES "^android")
	list(APPEND libs aaudio OpenSLES log m dl)
elseif(SIPCORE_TARGET MATCHES "^macos|^ios")
	list(APPEND libs "-framework CoreFoundation" "-framework Security"
		"-framework SystemConfiguration" "-framework AudioToolbox"
		"-framework CoreAudio" resolv)
	if(SIPCORE_TARGET MATCHES "^ios")
		list(APPEND libs "-framework AVFoundation")
	endif()
elseif(WIN32)
	list(APPEND libs ws2_32 iphlpapi winmm crypt32 ole32 oleaut32 uuid
		strmiids dbghelp bcrypt ksuser avrt)
endif()

add_library(sipcore SHARED src/sipcore.c src/testaudio.c src/speexaec.c src/trust.c)
target_include_directories(sipcore PRIVATE include third_party/dart ${CMAKE_INSTALL_PREFIX}/include ${BARESIP_INCLUDE}
	${RE_INCLUDE} ${RE_INCLUDE}/../rem)
target_compile_definitions(sipcore PRIVATE ${defs} SIPCORE_BUILD)
target_link_libraries(sipcore PRIVATE ${libs})
# Only the sipcore_ functions leave the library: baresip, libre, Opus,
# speexdsp and a static OpenSSL keep their symbols (list_, mem_, tls_,
# SSL_ ...) to themselves, so they cannot clash with another library of
# the app.
if(APPLE)
	set_target_properties(sipcore PROPERTIES INSTALL_RPATH "@loader_path"
		INSTALL_NAME_DIR "@rpath")
	target_link_options(sipcore PRIVATE "LINKER:-exported_symbol,_sipcore_*")
elseif(UNIX)
	set_target_properties(sipcore PROPERTIES INSTALL_RPATH "$ORIGIN")
	target_link_options(sipcore PRIVATE "LINKER:--exclude-libs,ALL")
endif()

# The self-test's WebSocket server brings its own libre (cli/wssserver.c).
add_executable(sipcore-cli cli/main.c cli/selftest.c cli/wssserver.c)
target_include_directories(sipcore-cli PRIVATE include ${RE_INCLUDE})
target_compile_definitions(sipcore-cli PRIVATE ${defs})
target_link_libraries(sipcore-cli PRIVATE sipcore ${RE_LIB} OpenSSL::SSL
	OpenSSL::Crypto Threads::Threads ${RE_LIBS})
if(APPLE)
	target_link_libraries(sipcore-cli PRIVATE "-framework CoreFoundation"
		"-framework SystemConfiguration" resolv)
elseif(WIN32)
	target_link_libraries(sipcore-cli PRIVATE ws2_32 iphlpapi winmm crypt32
		dbghelp bcrypt)
endif()
if(APPLE)
	set_target_properties(sipcore-cli PROPERTIES INSTALL_RPATH "@loader_path")
elseif(UNIX)
	set_target_properties(sipcore-cli PROPERTIES INSTALL_RPATH "$ORIGIN")
endif()

# The tests of native/patches, against baresip and libre themselves.
add_executable(sipcore-patches-test test/patches_test.c src/testaudio.c)
target_include_directories(sipcore-patches-test PRIVATE include
	${BARESIP_INCLUDE} ${RE_INCLUDE} ${RE_INCLUDE}/../rem)
target_compile_definitions(sipcore-patches-test PRIVATE ${defs} TESTAUDIO_TESTS)
target_link_libraries(sipcore-patches-test PRIVATE ${libs})

install(TARGETS sipcore sipcore-cli sipcore-patches-test
	RUNTIME DESTINATION bin LIBRARY DESTINATION bin ARCHIVE DESTINATION lib)
install(FILES include/sipcore.h DESTINATION include)
