// Package mips is the library of chips for the single-cycle MIPS32 course:
// InstrMem, DataMem, RegFile and ALU, built from generic parts.
//
// The chips come in step 2 of the build plan, with memories and memory
// files. Until then the library is empty, so that --lib core,mips (the
// default) already works.
package mips

import "github.com/ideras/mhdl/builtin"

// Library holds every chip of the mips library.
var Library = builtin.NewLibrary("mips")
