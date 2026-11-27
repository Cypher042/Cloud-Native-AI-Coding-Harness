package main

import (
	"github.com/pulumi/pulumi-azure-native-sdk/resources/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/storage/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		// Create an Azure Resource Group
		resourceGroup, err := resources.NewResourceGroup(ctx, "resourceGroup", nil)
		if err != nil {
			return err
		}

		// Create an Azure Storage Account
		account, err := storage.NewStorageAccount(ctx, "sa", &storage.StorageAccountArgs{
			ResourceGroupName: resourceGroup.Name,
			Sku: &storage.SkuArgs{
				Name: pulumi.String("Standard_LRS"),
			},
			Kind: pulumi.String("StorageV2"),
		})
		if err != nil {
			return err
		}
		container, err := storage.NewBlobContainer(ctx, "container", &storage.BlobContainerArgs{
		ResourceGroupName: resourceGroup.Name,
		AccountName:       account.Name,
		})
		if err != nil {
		return err
		}

		_, err = storage.NewBlob(ctx, "hello", &storage.BlobArgs{
		ResourceGroupName: resourceGroup.Name,
		AccountName:       account.Name,
		ContainerName:     container.Name,
		BlobName:          pulumi.String("hello.txt"),
		Source:            pulumi.NewStringAsset("Hello, Pulumi!"),
		})
		if err != nil {
		return err
		}

ctx.Export("containerName", container.Name)
		// Export the storage account name
		ctx.Export("storageAccountName", account.Name)

		return nil
	})
}
