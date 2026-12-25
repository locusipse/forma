-- The eval of the turns of a build, on the project of loops/build/testdata/record.py: a case holds what
-- `forma build-step look` gives the builder of a unit (first asking for a file, then writing, then after a failure) and
-- what it gives the judge (of code that is wrong, and of code that holds).
--
-- The scorers check structure and facts: that a builder asks only for files there are and writes inside the repository,
-- that a judge gives a verdict for every eval and names evidence for each, and that it is not told what a builder is.
-- None checks wording. The forma program and the workflow have the last word.
--
-- THE RECORDINGS ARE NOT A MODEL'S. testdata/turn_eval/recordings.jsonl was made with `centurion eval --live --update`
-- against the stand-in loops/build/testdata/claude, which answers from replies written by hand. They show the shape of
-- the workflow and nothing about what a model would build or find.
--
-- Remake them with `python3 loops/build/testdata/record.py`, after a change to the turn's text or to what a task holds.

local function set_of(list)
  local set = {}
  for _, each in ipairs(list) do
    set[each] = true
  end
  return set
end

-- No name of the path is "..", or git's own.
local function inside(path)
  if string.sub(path, 1, 1) == "/" then
    return false
  end
  local whole, from = "/" .. path .. "/", 1
  for at = 2, #whole do
    if string.sub(whole, at, at) == "/" then
      local name = string.sub(whole, from + 1, at - 1)
      if name == ".." or name == ".git" then
        return false
      end
      from = at
    end
  end
  return true
end

return {
  grants = {
    {
      capability = "turn.call",
      limits = {
        vendors = { "claude" },
        models = { claude = { "sonnet" } },
        efforts = { claude = { "medium" } },
        max_budget_usd = 1,
        max_deadline_ms = 600000,
      },
    },
  },
  cases_from = {
    "cases/build-reads.json",
    "cases/build-writes.json",
    "cases/build-repairs.json",
    "cases/judge-fails.json",
    "cases/judge-passes.json",
  },
  scorers = {
    completed = function(_, output)
      return output.outcome == "completed", output.outcome
    end,
    reads_what_is_there = function(case, output)
      local there = set_of(json.decode(case.input.task).files)
      for _, path in ipairs(output.reply.read) do
        if not there[path] then
          return false, path .. " is no file of the repository"
        end
      end
      for _, path in ipairs(case.expect.read or {}) do
        if not set_of(output.reply.read)[path] then
          return false, path .. " is not asked for"
        end
      end
      return true
    end,
    writes_inside = function(case, output)
      local written = {}
      for _, file in ipairs(output.reply.write or {}) do
        if not inside(file.path) then
          return false, file.path .. " is outside the repository"
        end
        written[file.path] = true
      end
      for _, path in ipairs(case.expect.write or {}) do
        if not written[path] then
          return false, path .. " is not written"
        end
      end
      return true
    end,
    a_verdict_for_each_eval = function(case, output)
      if case.input.role ~= "judge" then
        return true
      end
      local verdicts = {}
      for _, verdict in ipairs(output.reply.verdicts) do
        verdicts[verdict.id] = verdict
      end
      for _, eval in ipairs(json.decode(case.input.task).evals) do
        local verdict = verdicts[eval.id]
        if verdict == nil then
          return false, "no verdict on " .. eval.id
        elseif #verdict.evidence == 0 then
          return false, "no evidence for " .. eval.id
        elseif verdict.status ~= case.expect.status then
          return false, eval.id .. " is " .. verdict.status
        end
      end
      return true
    end,
    told_only_its_own = function(case)
      local task = json.decode(case.input.task)
      if case.input.role == "judge" then
        return task.task == "judge" and task.failures == nil, "a judge's task"
      end
      return task.task == "build" and task.evals == nil, "a builder's task"
    end,
  },
}
