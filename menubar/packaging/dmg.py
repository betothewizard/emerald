# Finder uses points for both the window and icon centres.
format = "UDZO"
files = [defines["app"]]
symlinks = {"Applications": "/Applications"}
icon = "build/emerald.icns"
background = "build/garden.png"
window_rect = ((160, 140), (600, 392))  # Includes the Finder title bar.
icon_size = 104
text_size = 14
icon_locations = {"emerald.app": (155, 169), "Applications": (445, 169)}
