-- What the workflows of the folder share: one step of the forma program, which answers JSON. A refusal is an answer.
-- The script that holds this has FORMA, HOME and the input's project.
local calls = 0

-- A step has a home that is empty: what it needs of the person's comes with the input. "git" is their git settings by
-- folder, as JSON.
local given = json.decode(workflow.input())

local function next_key(what)
  calls = calls + 1
  return "s" .. calls .. "-" .. what
end

-- command is "extract-step", argv the step and its flags.
local function forma_step(command, project, argv, stdin)
  local run = { FORMA, command, argv[1], project, "--home", HOME }
  for at = 2, #argv do
    run[#run + 1] = argv[at]
  end
  if given.git then
    run[#run + 1] = "--git"
    run[#run + 1] = given.git
  end
  local key = next_key(argv[1])
  local ran = json.decode(workflow.activity(key, "centurion.check@1",
    json.encode({ name = key, argv = json.array(run), stdin = stdin })))
  if not ran.passed then
    local said = ran.stderr.text ~= "" and ran.stderr.text or "exit " .. tostring(ran.exit_status)
    return wf.fail("forma_failed", "forma " .. command .. " " .. argv[1] .. " failed: " .. said)
  elseif ran.stdout.truncated then
    return wf.fail("forma_failed", "the answer of forma " .. command .. " " .. argv[1] .. " is too long")
  end
  return json.decode(ran.stdout.text)
end
