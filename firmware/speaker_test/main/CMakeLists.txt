idf_component_register(SRCS "main.cpp" "../../audio/speaker.cpp"
                       INCLUDE_DIRS "../../main" "../../audio"
                       PRIV_REQUIRES esp_driver_gpio esp_driver_i2c esp_driver_i2s)
include("../../audio/chime.cmake")
