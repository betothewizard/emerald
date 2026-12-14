cmake_minimum_required(VERSION 3.22)
project(emerald LANGUAGES CXX)

add_library(emerald_display INTERFACE)
target_include_directories(emerald_display INTERFACE display)
target_compile_features(emerald_display INTERFACE cxx_std_17)

include(CTest)
if(BUILD_TESTING)
  add_executable(display_test display/display_test.cpp)
  target_link_libraries(display_test PRIVATE emerald_display)
  add_test(NAME display_defaults COMMAND display_test)
endif()

option(EMERALD_SIMULATOR "Build the SDL desktop simulator" OFF)
if(EMERALD_SIMULATOR)
  enable_language(C)
  add_subdirectory(simulator)
endif()
