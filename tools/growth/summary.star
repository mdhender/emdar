# summary.star: every species' colonies, their economy, and their haulers.
#
#   emdar script --game G tools/growth/summary.star [-- AS_OF]
#
# AS_OF is the turn to read (default: the last released turn).

as_of = int(emdar.args[0]) if emdar.args else None
for sp in emdar.species(as_of = as_of):
    print("SP %d %s  EU %d  tech %s" % (sp.no, sp.name, sp.econ_units, sp.tech))
    for c in emdar.colonies(sp.no, as_of = as_of):
        e = c.economy
        print("   %s %s %d %d %d #%d  mi %d ma %d pop %d  %s" % (
            c.name, c.kind, c.x, c.y, c.z, c.pn, c.mi_base, c.ma_base, c.pop_units,
            "" if e == None else "lsn %d pen %d%% eus %d spend %d" % (e.lsn, e.penalty, e.colony_eus, e.spendable),
        ))
    for s in emdar.ships(sp.no, as_of = as_of):
        if s.tonnage > 1:
            print("   %s %s %d %d %d  cargo %s  load %s unload %s" % (
                s.designation, s.status, s.x, s.y, s.z, s.cargo, s.loading_point, s.unloading_point,
            ))
