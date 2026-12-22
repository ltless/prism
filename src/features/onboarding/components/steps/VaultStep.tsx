"use client";

import { ShieldCheck } from "@phosphor-icons/react";
import { PinInput } from "@/features/settings/components/PinInput";

interface VaultStepProps {
 pin: string;
 onPinChange: (pin: string) => void;
}

export function VaultStep({ pin, onPinChange }: VaultStepProps) {
 return (
 <div className="flex w-full flex-col items-center gap-7">
 <PinInput
 value={pin}
 onChange={onPinChange}
 maxLength={6}
 />

 <p className="glass-chip flex items-start gap-2.5 rounded-[1.25rem] p-4 text-left">
 <ShieldCheck className="mt-px shrink-0 text-main-text" size={15} weight="light" />
 <span className="text-[12px] leading-relaxed text-muted-text">
 Your PIN is hashed and stored locally. It is required to open private media.
 </span>
 </p>
 </div>
 );
}
