-- Hyprland 0.57.2 aborts (RASSERT in renderBorder) when a tiled window gets a
-- zero or negative size, which happens with many windows on one workspace.
-- Past MAX_TILED, extra windows open floating instead.
local MAX_TILED = 8
local floated = 0

local function guard(window, workspace)
  workspace = workspace or (window and window.workspace)
  if not window or not workspace or window.floating then
    return
  end

  local tiled = 0
  for _, other in ipairs(hl.get_workspace_windows(workspace)) do
    if other.mapped and not other.floating then
      tiled = tiled + 1
    end
  end
  if tiled <= MAX_TILED then
    return
  end

  local target = "address:" .. window.address
  local step = 40 * (floated % 8)
  floated = floated + 1
  hl.dispatch(hl.dsp.window.float({ action = "on", window = target }))
  hl.dispatch(hl.dsp.window.resize({ x = 1100, y = 700, window = target }))
  hl.dispatch(hl.dsp.window.move({ x = 120 + step, y = 90 + step, window = target }))
end

hl.on("window.open", function(window) guard(window) end)
hl.on("window.move_to_workspace", function(window, workspace) guard(window, workspace) end)
