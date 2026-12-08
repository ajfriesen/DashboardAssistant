# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# da-wakeword: our main.cpp on top of three upstream source trees, handed in
# by da-wakeword.nix (no FetchContent, no network):
#
#   TFLM_DIR         TensorFlow Lite Micro (tensorflow/tflite-micro)
#   FRONTEND_DIR     pymicro-features (rhasspy/pymicro-features), for its copy
#                    of TensorFlow's microfrontend and kissfft
#   FLATBUFFERS_DIR  flatbuffers headers at the version TFLM pins
#
# TFLM's own build is a Makefile that downloads its dependencies. Its library
# is the sources its `list_library_sources` target prints; these globs
# reproduce that list for the reference kernels (no optimized kernel dir, no
# signal library) and leave out the generated test data it adds.
cmake_minimum_required(VERSION 3.20)
project(da-wakeword C CXX)

set(CMAKE_C_STANDARD 17)
set(CMAKE_CXX_STANDARD 17)

foreach(dir TFLM_DIR FRONTEND_DIR FLATBUFFERS_DIR)
  if(NOT ${dir})
    message(FATAL_ERROR "${dir} is not set")
  endif()
endforeach()

find_package(nlohmann_json 3 REQUIRED)

set(TFLM ${TFLM_DIR}/tensorflow/lite/micro)
file(GLOB TFLM_SOURCES
  ${TFLM}/*.cc
  ${TFLM}/arena_allocator/*.cc
  ${TFLM}/memory_planner/*.cc
  ${TFLM}/kernels/*.cc
  ${TFLM}/kernels/internal/*.cc
  ${TFLM}/kernels/internal/reference/*.cc)
list(FILTER TFLM_SOURCES EXCLUDE REGEX "_test\\.cc$|_test_common\\.cc$|_generated_data\\.cc$")

add_library(tflm STATIC ${TFLM_SOURCES})
target_include_directories(tflm PUBLIC ${TFLM_DIR} ${FLATBUFFERS_DIR}/include)
# TFLM's Makefile flags for a host build.
target_compile_definitions(tflm PUBLIC
  TFLM_REMOVE_VIRTUAL_DELETE
  TF_LITE_DISABLE_X86_NEON
  TF_LITE_USE_CTIME
  FLATBUFFERS_LOCALE_INDEPENDENT=0
  FLATBUFFERS_PREFER_PRINTF=1)
target_compile_options(tflm PRIVATE
  $<$<COMPILE_LANGUAGE:CXX>:-fno-rtti -fno-exceptions -fno-threadsafe-statics>
  -ffunction-sections -fdata-sections)

# The audio frontend exactly as pymicro-features builds it (its setup.py), so
# the features match the ones Home Assistant's own microWakeWord stack
# computes. Its copy of TensorFlow's microfrontend does the filterbank and
# window set-up in float where TensorFlow's does it in double, which moves the
# output by up to ~20 steps; this is the one the parity check holds us to.
set(FE ${FRONTEND_DIR}/tensorflow/lite/experimental/microfrontend/lib)
add_library(microfrontend STATIC
  ${FE}/kiss_fft_int16.cc
  ${FE}/fft.cc ${FE}/fft_util.cc
  ${FE}/filterbank.cc ${FE}/filterbank_util.cc
  ${FE}/frontend.cc ${FE}/frontend_util.cc
  ${FE}/log_lut.cc ${FE}/log_scale.cc ${FE}/log_scale_util.cc
  ${FE}/noise_reduction.cc ${FE}/noise_reduction_util.cc
  ${FE}/pcan_gain_control.cc ${FE}/pcan_gain_control_util.cc
  ${FE}/window.cc ${FE}/window_util.cc
  ${FRONTEND_DIR}/kissfft/kiss_fft.cc ${FRONTEND_DIR}/kissfft/tools/kiss_fftr.cc)
target_include_directories(microfrontend PUBLIC ${FRONTEND_DIR} ${FRONTEND_DIR}/kissfft)
target_compile_definitions(microfrontend PRIVATE FIXED_POINT=16)

add_executable(da-wakeword main.cpp)
target_link_libraries(da-wakeword PRIVATE tflm microfrontend nlohmann_json::nlohmann_json m)
target_link_options(da-wakeword PRIVATE -Wl,--gc-sections)
install(TARGETS da-wakeword)
