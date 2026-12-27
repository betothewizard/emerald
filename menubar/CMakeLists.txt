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

FetchContent_Declare(mediaremote
  URL https://codeload.github.com/ungive/mediaremote-adapter/tar.gz/refs/tags/v0.9.1
  URL_HASH SHA256=f8f5e10fe179740d33fe5f70742e8fd042a2879241877e750be6c74c13a0e385)
FetchContent_MakeAvailable(mediaremote)
# Upstream defaults to a universal framework, even for a single-arch app.
if(CMAKE_OSX_ARCHITECTURES)
  set_property(TARGET MediaRemoteAdapter PROPERTY OSX_ARCHITECTURES "${CMAKE_OSX_ARCHITECTURES}")
endif()
set_target_properties(MediaRemoteAdapterTestClient PROPERTIES EXCLUDE_FROM_ALL TRUE)

add_executable(emerald-menubar main.mm AgentMonitor.mm Integrations.mm NowPlaying.mm Notch.mm NotchSpace.mm ../display/scene.cpp)
add_dependencies(emerald-menubar MediaRemoteAdapter)
target_include_directories(emerald-menubar PRIVATE ../simulator)
target_compile_options(emerald-menubar PRIVATE $<$<COMPILE_LANGUAGE:OBJCXX>:-fobjc-arc>)
target_compile_definitions(emerald-menubar PRIVATE EMERALD_DESKTOP)
target_link_libraries(emerald-menubar PRIVATE sqlite3 emerald_display lvgl::lvgl Threads::Threads "-framework Cocoa" "-framework QuartzCore")

option(EMERALD_UPDATES "Include Sparkle in the distributed app" OFF)
if(EMERALD_UPDATES)
  FetchContent_Declare(sparkle
    URL https://github.com/sparkle-project/Sparkle/releases/download/2.11.0/Sparkle-2.11.0.tar.xz
    URL_HASH SHA256=34940e60a4f8a0b1c3bcbb8a6ecc15a0708b55d0b667e9a3bfc732df354bb89e)
  FetchContent_MakeAvailable(sparkle)
  target_compile_definitions(emerald-menubar PRIVATE EMERALD_UPDATES)
  target_link_libraries(emerald-menubar PRIVATE "${sparkle_SOURCE_DIR}/Sparkle.framework")
  set_target_properties(emerald-menubar PROPERTIES
    BUILD_WITH_INSTALL_RPATH TRUE INSTALL_RPATH "@executable_path/../Frameworks")
endif()

if(BUILD_TESTING)
  add_executable(display_selection_test display_selection_test.cpp)
  target_link_libraries(display_selection_test PRIVATE emerald_display)
  add_test(NAME display_selection COMMAND display_selection_test)
  add_executable(now_playing_test now_playing_test.mm NowPlaying.mm)
  target_compile_options(now_playing_test PRIVATE -fobjc-arc)
  target_link_libraries(now_playing_test PRIVATE emerald_display "-framework Cocoa")
  add_test(NAME now_playing COMMAND now_playing_test)
  add_executable(monitor_test monitor_test.mm AgentMonitor.mm)
  target_compile_options(monitor_test PRIVATE -fobjc-arc)
  target_link_libraries(monitor_test PRIVATE sqlite3 "-framework Cocoa")
  add_test(NAME monitor COMMAND monitor_test)
  add_executable(integrations_test integrations_test.mm Integrations.mm)
  target_compile_options(integrations_test PRIVATE -fobjc-arc)
  target_link_libraries(integrations_test PRIVATE "-framework Foundation")
  add_test(NAME integrations COMMAND integrations_test "${CMAKE_CURRENT_SOURCE_DIR}")
  add_test(NAME menubar_headless COMMAND emerald-menubar --test)
  if(EMERALD_UPDATES)
    # The headless binary is outside the packaged .app.
    set_tests_properties(menubar_headless PROPERTIES ENVIRONMENT "DYLD_FRAMEWORK_PATH=${sparkle_SOURCE_DIR}")
  endif()
endif()
