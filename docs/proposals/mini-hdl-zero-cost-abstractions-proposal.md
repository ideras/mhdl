## Mini-HDL zero cost abstractions proposal additions

### Structs for bits

```cpp
struct ControlOut {
    regDst,
    aluSrc,
    memToReg,
    regWrite,
    memRead,
    memWrite,
    branch,
    aluOp: [2]
}

ControlOut {
    regDst: 1'b1,
    aluSrc: 1'b0,
    memToReg: 1'b0,
    regWrite: 1'b1,
    memRead: 1'b0,
    memWrite: 1'b0,
    branch: 1'b0,
    aluOp: 2'b10
} // equivalent to one line 9'b1_0_0_1_0_0_0_10
```

### Enums

```cpp
enum AluOp: [4] {
    Add = 4'b0010,     // lw, sw, addi: add
    Sub = 4'b0110,     // beq: sub
    Addu = 4'b0010,     // add, addu
    Sub = 4'b0110,     // sub, subu
    Or = 4'b0001,     // or
    Xor = 4'b0011,     // xor
    Nor = 4'b1100,     // nor
    Slt = 4'b0111,     // slt
    Sltu = 4'b1000,     // sltu
    Sll = 4'b0100,     // sll
    Srl = 4'b0101,     // srl
    Sra = 4'b1001,     // sra
    And = 4'b0000      // and, and any other funct
}
```