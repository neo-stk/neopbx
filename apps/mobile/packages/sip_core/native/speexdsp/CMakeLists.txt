# The echo canceller and the preprocessor (noise suppression) of speexdsp as
# one static library, floating point, without its build system: the
# engine's audio filter (src/speexaec.c) needs only these parts.
cmake_minimum_required(VERSION 3.18)
project(speexdsp C)

set(SPEEXDSP_SRC "" CACHE PATH "the speexdsp checkout")
set(gen ${CMAKE_CURRENT_BINARY_DIR}/include/speex)
file(WRITE ${gen}/speexdsp_config_types.h
"#ifndef __SPEEX_TYPES_H__
#define __SPEEX_TYPES_H__
#include <stdint.h>
typedef int16_t spx_int16_t;
typedef uint16_t spx_uint16_t;
typedef int32_t spx_int32_t;
typedef uint32_t spx_uint32_t;
#endif
")
set(lib ${SPEEXDSP_SRC}/libspeexdsp)
add_library(speexdsp STATIC ${lib}/mdf.c ${lib}/preprocess.c ${lib}/filterbank.c
	${lib}/fftwrap.c ${lib}/smallft.c)
target_compile_definitions(speexdsp PRIVATE FLOATING_POINT USE_SMALLFT EXPORT=)
target_include_directories(speexdsp PUBLIC ${CMAKE_CURRENT_BINARY_DIR}/include ${gen}
	${SPEEXDSP_SRC}/include)
if(NOT MSVC)
	target_link_libraries(speexdsp PRIVATE m)
endif()
install(TARGETS speexdsp ARCHIVE DESTINATION lib)
install(FILES ${SPEEXDSP_SRC}/include/speex/speex_echo.h
	${SPEEXDSP_SRC}/include/speex/speex_preprocess.h
	${SPEEXDSP_SRC}/include/speex/speexdsp_types.h
	${gen}/speexdsp_config_types.h DESTINATION include/speex)
