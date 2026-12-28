idf_component_register(
    SRCS
        "main.cpp"
        "hw.cpp"
        "../audio/speaker.cpp"
        "storage.cpp"
        "volume_control.cpp"
        "net.cpp"
        "setup.cpp"
        "../../display/scene.cpp"
    EMBED_TXTFILES "setup.html"
    INCLUDE_DIRS
        "."
        "../../display"
        "../audio"
    REQUIRES
        bootloader_support
        driver
        esp_driver_gpio
        esp_driver_i2c
        esp_driver_i2s
        esp_driver_ledc
        esp_driver_spi
        esp_event
        esp_http_client
        esp_http_server
        esp_lcd
        esp_netif
        esp_timer
        esp_wifi
        lwip
        mbedtls
        nvs_flash
        espressif__esp_lcd_ili9341
        lvgl__lvgl
)

include("../audio/chime.cmake")

target_compile_features(${COMPONENT_LIB} PRIVATE cxx_std_17)

# Track both creation and removal of the one-time provisioning header.
if(NOT CMAKE_SCRIPT_MODE_FILE)
    file(GLOB pairing_header CONFIGURE_DEPENDS "${CMAKE_CURRENT_LIST_DIR}/../build/pair_mac.hpp")
    if(pairing_header)
        set_source_files_properties(setup.cpp PROPERTIES COMPILE_DEFINITIONS EMERALD_PAIR_MAC)
    endif()
endif()
