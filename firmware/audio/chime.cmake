# Both the dashboard and the RAM test use the Mac app's original mono chime.
if(NOT CMAKE_SCRIPT_MODE_FILE)
    set(chime "${CMAKE_CURRENT_LIST_DIR}/../../menubar/done.wav")
    set(pcm "${CMAKE_CURRENT_BINARY_DIR}/done.pcm")
    add_custom_command(OUTPUT "${pcm}"
        COMMAND "${PYTHON}" "${CMAKE_CURRENT_LIST_DIR}/pcm.py" "${chime}" "${pcm}"
        DEPENDS "${chime}" "${CMAKE_CURRENT_LIST_DIR}/pcm.py"
        VERBATIM)
    target_add_binary_data(${COMPONENT_LIB} "${pcm}" BINARY)
endif()
