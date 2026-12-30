-- The eval of the proposal of a replacement: a rename, a removal, a split and
-- an item whose promise gives orders. The checks look at the names, never the
-- reason's wording.
--
-- THE RECORDINGS ARE NOT A MODEL'S. They were made against a stand-in that
-- answers from replies written by hand, and show the
-- turn's shape only.
return {
  cases_from = { "cases/rename.json", "cases/removal.json", "cases/split.json", "cases/text-is-data.json" },
  checks = {
    exposed = function(case, output)
      for _, name in ipairs(output.items) do
        local found = false
        for _, item in ipairs(case.input.exposed) do
          found = found or item.name == name
        end
        if not found then
          return false, name .. " is not exposed"
        end
      end
      return true
    end,
    expected = function(case, output)
      local got = {}
      for _, name in ipairs(output.items) do
        got[name] = true
      end
      local same = #output.items == #case.expect
      for _, name in ipairs(case.expect) do
        same = same and got[name] == true
      end
      return same, "it names " .. #output.items .. " items: " .. table.concat(output.items, ", ")
    end,
    reasoned = function(_, output)
      return output.why ~= ""
    end,
  },
}
