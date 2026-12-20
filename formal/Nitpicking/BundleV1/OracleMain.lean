import Nitpicking.BundleV1.Differential

/-!
Thin executable entry point for the `crdt-oracle` native binary. Keeping `_root_.main` outside
the `Nitpicking` library prevents declaration collisions when future proof areas add their own
executables.
-/

def main : IO UInt32 :=
  Nitpicking.BundleV1.runCrdtOracle
