local ttt = require("ttt")
local decorations = require("ttt.decorations")
local editor = require("ttt.editor")
local events = require("ttt.events")
local json = require("ttt.json")
local net = require("ttt.net")

local function request_completion(prefix, suffix, callback)
  local body = {
    model = "qwen2.5-coder:1.5b-base",
    prompt = "<|fim_prefix|>" .. prefix .. "<|fim_suffix|>" .. suffix .. "<|fim_middle|>",
    raw = true,
    stream = false,
    options = {
      num_predict = 64,
      temperature = 0,
      stop = { "\n", "\r", "<|endoftext|>", "<|fim_pad|>" },
    },
  }

  net.post_async("http://127.0.0.1:11434/api/generate", {
    headers = { ["Content-Type"] = "application/json" },
    body = json.encode(body),
  }, function(response)
    local decoded = response.status == 200 and json.decode(response.body)
    if type(decoded) ~= "table" or type(decoded.response) ~= "string" then
      callback(nil, "Ollama request failed. Check that Ollama is running and qwen2.5-coder:1.5b-base is installed.")
      return
    end
    callback(decoded.response)
  end)
end

local function context_slice(first, last)
  local parts = {}
  for index = first, last do
    parts[#parts + 1] = editor.get_line(index)
  end
  return table.concat(parts, "\n")
end

local function get_context(anchor)
  local offset = editor.col_to_byte(anchor.text, anchor.col)
  local first = math.max(1, anchor.line - 12)
  local last = math.min(editor.line_count(), anchor.line + 6)
  local prefix = context_slice(first, anchor.line - 1)
  local suffix = context_slice(anchor.line + 1, last)
  prefix = (first < anchor.line and prefix .. "\n" or "") .. anchor.text:sub(1, offset - 1)
  suffix = anchor.text:sub(offset) .. (last > anchor.line and "\n" .. suffix or "")

  local prefix_start = math.max(1, #prefix - 2047)
  while prefix:byte(prefix_start) and prefix:byte(prefix_start) >= 128 and prefix:byte(prefix_start) < 192 do
    prefix_start = prefix_start + 1
  end
  local suffix_end = math.min(#suffix, 1024)
  while suffix:byte(suffix_end + 1) and suffix:byte(suffix_end + 1) >= 128 and suffix:byte(suffix_end + 1) < 192 do
    suffix_end = suffix_end - 1
  end
  return prefix:sub(prefix_start), suffix:sub(1, suffix_end)
end

local function current_anchor()
  local path = editor.file_path()
  local cursor = editor.cursor()
  if not path or path == "" or not cursor or editor.selection().active or #editor.get_cursors() ~= 1 then
    return nil
  end
  return { path = path, line = cursor.line, col = cursor.col, text = editor.current_line() }
end

local function matches(anchor)
  local current = current_anchor()
  return current and current.path == anchor.path and current.line == anchor.line
    and current.col == anchor.col and current.text == anchor.text
end

local generation = 0
local ready
local preview
local in_flight = false
local accepting = false
local reported_error = false

local function invalidate()
  generation = generation + 1
  ready = nil
  if preview then
    decorations.clear(preview.anchor.path)
    preview = nil
  end
end

local function dispatch()
  if in_flight or not ready then
    return
  end
  local anchor = ready
  ready = nil
  if not matches(anchor) then
    return
  end
  local prefix, suffix = get_context(anchor)
  if not prefix:match("%S") then
    return
  end

  in_flight = true
  local requested_generation = generation
  request_completion(prefix, suffix, function(text, err)
    in_flight = false
    if err then
      if not reported_error then
        ttt.log("warn", err)
        reported_error = true
      end
    else
      reported_error = false
      if requested_generation == generation and matches(anchor) then
        text = text:match("^[^\r\n]*")
        if #text <= 512 and text:match("%S") and not text:find("%c") then
          decorations.set(anchor.path, { { line = anchor.line, col = anchor.col, ghost_text = text } })
          preview = { anchor = anchor, text = text }
        end
      end
    end
    dispatch()
  end)
end

local schedule, cancel = ttt.debounce(300, function(path)
  local anchor = current_anchor()
  if anchor and anchor.path == path then
    ready = anchor
    dispatch()
  end
end)

local function dismiss()
  cancel()
  invalidate()
end

ttt.register({})
events.on("editor.change", function(path)
  dismiss()
  if not accepting and path ~= "" then
    schedule(path)
  end
end)
events.on("tab.change", dismiss)
events.on("cursor.change", function()
  invalidate()
end)
events.on("key.press", function(event)
  if event.mod then
    return false
  end
  if event.key == "Esc" or event.key == "Escape" then
    local visible = preview ~= nil and matches(preview.anchor)
    dismiss()
    return visible
  end
  if event.key ~= "Tab" or not preview then
    return false
  end

  local suggestion = preview
  dismiss()
  local anchor = suggestion.anchor
  if not matches(anchor) then
    return false
  end
  accepting = true
  editor.begin_undo_group()
  editor.insert(anchor.line, anchor.col, suggestion.text)
  editor.set_cursor(anchor.line, anchor.col + editor.byte_to_col(suggestion.text, #suggestion.text + 1) - 1)
  editor.end_undo_group()
  accepting = false
  return true
end)
