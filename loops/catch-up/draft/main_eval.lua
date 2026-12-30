-- The eval of the draft of fixes: items whose change the requiring node's
-- intent no longer fits. The checks look at which node is edited and which
-- keys are written, never the wording.
--
-- THE RECORDINGS ARE NOT A MODEL'S. They were made against a stand-in that
-- answers from replies written by hand, and show the
-- turn's shape only.
local WRITABLE = { intent = true, invariants = true, accept = true }

return {
  cases_from = { "cases/currency.json", "cases/unit.json" },
  checks = {
    fixes = function(case, output)
      return #output.edits == 1 and output.edits[1].node == case.input.nodes[1].id, #output.edits .. " edits"
    end,
    writable = function(_, output)
      for _, edit in ipairs(output.edits) do
        if edit.manifest ~= "" then
          for key in pairs(json.decode(edit.manifest)) do
            if not WRITABLE[key] then
              return false, "it writes " .. key
            end
          end
        elseif edit.text == "" then
          return false, "an edit changes nothing"
        end
      end
      return true
    end,
    reasoned = function(_, output)
      return output.why ~= ""
    end,
  },
}
