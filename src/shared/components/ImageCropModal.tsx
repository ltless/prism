"use client";

import { useState, useCallback, useRef } from "react";
import { createPortal } from "react-dom";
import Cropper, { Area } from "react-easy-crop";
import { m } from "motion/react";
import { X, Check, ArrowCounterClockwise } from "@phosphor-icons/react";
import { getCroppedImg } from "../utils/cropImage";
import { toast } from "sonner";
import { useFocusTrap } from "../hooks/useFocusTrap";
import { useScrollLock } from "../hooks/useScrollLock";
import { useReducedMotion } from "../hooks/useReducedMotion";

interface ImageCropModalProps {
 image: string;
 aspect: number;
 isOpen: boolean;
 onClose: () => void;
 onCropComplete: (croppedBlob: Blob) => void;
 title?: string;
}

export function ImageCropModal({
 image,
 aspect,
 onClose,
 onCropComplete,
 title = "Crop Image"
}: ImageCropModalProps) {
 const [crop, setCrop] = useState({ x: 0, y: 0 });
 const [zoom, setZoom] = useState(1);
 const croppedAreaPixelsRef = useRef<Area | null>(null);

  const modalRef = useRef<HTMLDivElement>(null);
  useFocusTrap(modalRef, true);
  useScrollLock(true);
  const reduced = useReducedMotion();

  const onCropChange = useCallback((crop: { x: number; y: number }) => {
  setCrop(crop);
  }, []);

 const onZoomChange = useCallback((zoom: number) => {
 setZoom(zoom);
 }, []);

 const onCropCompleteInternal = useCallback((_croppedArea: Area, croppedAreaPixels: Area) => {
 croppedAreaPixelsRef.current = croppedAreaPixels;
 }, []);

 const handleSave = async () => {
 if (croppedAreaPixelsRef.current) {
 try {
 const croppedBlob = await getCroppedImg(image, croppedAreaPixelsRef.current);
 if (croppedBlob) {
 onCropComplete(croppedBlob);
 onClose();
 }
 } catch {
 toast.error("Failed to crop image");
 }
 }
 };

 if (typeof document === "undefined") return null;

 return createPortal(
  <div ref={modalRef} role="dialog" aria-modal="true" aria-labelledby="image-crop-modal-title" className="fixed inset-0 z-modal flex items-center justify-center p-4">
  {/* Backdrop */}
  <m.div
  initial={{ opacity: 0 }}
  animate={{ opacity: 1 }}
  exit={{ opacity: 0 }}
  transition={{ duration: reduced ? 0 : 0.2 }}
  onClick={onClose}
  className="glass-overlay absolute inset-0"
  />

  {/* Modal */}
  <m.div
  initial={{ scale: reduced ? 1 : 0.9, opacity: 0 }}
  animate={{ scale: 1, opacity: 1 }}
  exit={{ scale: reduced ? 1 : 0.9, opacity: 0 }}
  transition={{ duration: reduced ? 0 : 0.2 }}
  className="glass-strong relative flex w-full max-w-xl flex-col overflow-hidden rounded-[2rem]"
 >
 {/* Header */}
 <div className="flex items-center justify-between gap-3 border-b border-main-border/50 px-5 py-4 sm:px-6">
 <h3 id="image-crop-modal-title" className="text-[13px] font-medium tracking-[-0.01em] text-main-text">
 {title}
 </h3>
 <button
 	type="button"
 	onClick={onClose}
 	aria-label="Close"
 	className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-full text-muted-text transition-colors ease-out-expo hover:bg-main-text/[0.06] hover:text-main-text"
 >
 <X size={14} weight="light" />
 </button>
 </div>

 {/* Cropper Area */}
 <div className="relative h-[300px] w-full bg-black/40 md:h-[400px]">
 <Cropper
 image={image}
 crop={crop}
 zoom={zoom}
 aspect={aspect}
 onCropChange={onCropChange}
 onZoomChange={onZoomChange}
 onCropComplete={onCropCompleteInternal}
 classes={{
 containerClassName: "rounded-none",
 mediaClassName: "max-w-none"
 }}
 />
 </div>

 {/* Footer / Controls */}
 <div className="space-y-6 p-5 sm:p-6">
 <div className="flex flex-col gap-3">
 <div className="flex items-center justify-between text-[11px] font-medium uppercase tracking-[0.14em] text-muted-text">
 <span>Magnification</span>
 <span className="tabular-nums tracking-normal text-main-text">{Math.round(zoom * 100)}%</span>
 </div>
 <input
 type="range"
 value={zoom}
 min={1}
 max={3}
 step={0.1}
        aria-label="Zoom"
 onChange={(e) => onZoomChange(Number(e.target.value))}
 className="w-full cursor-pointer"
 />
 </div>

 <div className="flex gap-2">
 <button
 type="button"
 onClick={() => {
 setZoom(1);
 setCrop({ x: 0, y: 0 });
 }}
 className="glass-chip flex h-11 flex-1 cursor-pointer items-center justify-center gap-2 rounded-full text-[12px] font-medium text-main-text transition-colors ease-out-expo hover:bg-main-text/[0.06]"
 >
 <ArrowCounterClockwise size={14} weight="light" />
 Reset
 </button>
 <button
 type="button"
 onClick={handleSave}
 className="flex h-11 flex-[2] cursor-pointer items-center justify-center gap-2 rounded-full bg-primary text-[12px] font-medium text-primary-foreground transition-opacity ease-out-expo hover:opacity-90"
 >
 <Check size={14} weight="bold" />
 Confirm Selection
 </button>
 </div>
 </div>
 </m.div>
 </div>,
 document.body
 );
}
