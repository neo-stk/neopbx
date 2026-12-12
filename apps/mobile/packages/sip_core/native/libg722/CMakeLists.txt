# libg722's two codec sources as one static library. Its own CMake file
# picks up its Python module on case-insensitive file systems and passes
# GCC flags to MSVC, so build.sh builds it with this one.
cmake_minimum_required(VERSION 3.18)
project(g722 C)

set(G722_SRC "" CACHE PATH "the libg722 checkout")
add_library(g722 STATIC ${G722_SRC}/g722_encode.c ${G722_SRC}/g722_decode.c)
target_include_directories(g722 PUBLIC ${G722_SRC})
install(TARGETS g722 ARCHIVE DESTINATION lib)
file(GLOB headers ${G722_SRC}/g722*.h)
install(FILES ${headers} DESTINATION include)
