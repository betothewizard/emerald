idf_component_register(
    SRCS
        "main.cpp"
        "hw.cpp"
        "storage.cpp"
        "net.cpp"
        "setup.cpp"
        "../../display/scene.cpp"
    EMBED_TXTFILES "setup.html"
    INCLUDE_DIRS
        "."
        "../../display"
    REQUIRES
        bootloader_support
        driver
        esp_driver_gpio
        esp_driver_i2c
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

target_compile_features(${COMPONENT_LIB} PRIVATE cxx_std_17)
