find_package(Threads REQUIRED)
include(FetchContent)
if(POLICY CMP0135)
  cmake_policy(SET CMP0135 NEW)
endif()

if(NOT TARGET lvgl::lvgl)
  set(LV_CONF_PATH "${CMAKE_SOURCE_DIR}/simulator/lv_conf.h")
  set(LV_CONF_BUILD_DISABLE_EXAMPLES ON)
  set(LV_CONF_BUILD_DISABLE_DEMOS ON)
  set(LV_CONF_BUILD_DISABLE_THORVG_INTERNAL ON)
  FetchContent_Declare(lvgl
    URL https://codeload.github.com/lvgl/lvgl/tar.gz/refs/tags/v9.2.2
    URL_HASH SHA256=129b4e00e06639fa79d7e8a6cab3c1ecce2445b1a246652ccd34f22e7b17ad6f)
  FetchContent_MakeAvailable(lvgl)
endif()

add_executable(emerald-menubar main.mm ../display/scene.cpp)
target_include_directories(emerald-menubar PRIVATE ../simulator)
target_compile_options(emerald-menubar PRIVATE $<$<COMPILE_LANGUAGE:OBJCXX>:-fobjc-arc>)
target_compile_definitions(emerald-menubar PRIVATE EMERALD_DESKTOP)
target_link_libraries(emerald-menubar PRIVATE emerald_display lvgl::lvgl Threads::Threads "-framework Cocoa")

if(BUILD_TESTING)
  add_test(NAME menubar_headless COMMAND emerald-menubar --test)
endif()
